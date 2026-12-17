package cloudamqp

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/cloudamqp/terraform-provider-cloudamqp/api"
	"github.com/hashicorp/terraform-plugin-framework/path"
	fwresource "github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
)

// Unit tests for cloudamqp_extra_disk_size against a fake CloudAMQP API. Like the real API, a
// resize with the current size answers "No changes", otherwise all nodes are marked as not
// configured until the resize is done. Nodes are resized one at a time.

const extraDiskTestInstanceID = 4567

type fakeExtraDiskNode struct {
	Name               string `json:"name"`
	Configured         bool   `json:"configured"`
	DiskSize           int64  `json:"disk_size"`
	AdditionalDiskSize int64  `json:"additional_disk_size"`
}

type fakeExtraDiskAPI struct {
	mu       sync.Mutex
	requests []string // "METHOD path body" for write calls

	nodes      []*fakeExtraDiskNode
	resizeTime int            // number of node polls each node stays not configured after a resize
	pending    []int          // polls left per node, nodes are resized in order
	gone       bool           // the instance is deleted, everything responds 404
	abort      bool           // the resize is aborted, nodes are configured but keep their size
	waitPolls  []time.Time    // node polls while a resize is running
	readErrors int            // 503 responses left for node reads
	failDone   bool           // node reads respond 503 once a resize is done
	failWrite  map[string]any // body of the response to write calls
	failStatus int            // status code of failWrite, 400 when not set
}

func newFakeExtraDiskAPI(t *testing.T, nodes int) (*fakeExtraDiskAPI, *httptest.Server) {
	fake := &fakeExtraDiskAPI{resizeTime: 1}
	for i := range nodes {
		fake.nodes = append(fake.nodes, &fakeExtraDiskNode{
			Name:       fmt.Sprintf("test-node-0%d", i+1),
			Configured: true,
			DiskSize:   10,
		})
	}
	server := httptest.NewServer(http.HandlerFunc(fake.handle))
	t.Cleanup(server.Close)
	return fake, server
}

func (f *fakeExtraDiskAPI) handle(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()

	w.Header().Set("Content-Type", "application/json")
	basePath := fmt.Sprintf("/api/instances/%d", extraDiskTestInstanceID)

	var body map[string]any
	if r.Method != http.MethodGet {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		recorded, _ := json.Marshal(body)
		f.requests = append(f.requests, fmt.Sprintf("%s %s %s", r.Method, r.URL.Path, recorded))
	}

	if f.gone {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "instance not found"})
		return
	}

	switch {
	case r.Method == http.MethodGet && r.URL.Path == basePath+"/nodes":
		if f.readErrors > 0 {
			f.readErrors--
			writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "service unavailable"})
			return
		}
		if f.failDone && f.pending != nil && !slices.ContainsFunc(f.nodes, func(n *fakeExtraDiskNode) bool { return !n.Configured }) {
			writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "service unavailable"})
			return
		}
		f.poll()
		writeJSON(w, http.StatusOK, f.nodes)
	case r.Method == http.MethodPut && r.URL.Path == basePath+"/disk":
		if f.failWrite != nil {
			status := f.failStatus
			if status == 0 {
				status = http.StatusBadRequest
			}
			writeJSON(w, status, f.failWrite)
			return
		}
		size := int64(body["extra_disk_size"].(float64))
		if size == f.nodes[0].AdditionalDiskSize {
			writeJSON(w, http.StatusOK, map[string]any{"message": "No changes"})
			return
		}
		f.pending = make([]int, len(f.nodes))
		for i, node := range f.nodes {
			node.Configured = false
			if !f.abort {
				node.AdditionalDiskSize = size
			}
			f.pending[i] = f.resizeTime
		}
		writeJSON(w, http.StatusOK, map[string]any{"message": "Disk resize started."})
	default:
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "not found"})
	}
}

// poll moves the resize forward, one node at a time
func (f *fakeExtraDiskAPI) poll() {
	if slices.ContainsFunc(f.nodes, func(n *fakeExtraDiskNode) bool { return !n.Configured }) {
		f.waitPolls = append(f.waitPolls, time.Now())
	}
	for i, node := range f.nodes {
		if node.Configured {
			continue
		}
		if f.pending[i] > 0 {
			f.pending[i]--
			return
		}
		node.Configured = true
		return
	}
}

func (f *fakeExtraDiskAPI) checkRequests(expected ...string) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		f.mu.Lock()
		defer f.mu.Unlock()
		if !slices.Equal(f.requests, expected) {
			return fmt.Errorf("unexpected requests\nwant: %q\n got: %q", expected, f.requests)
		}
		return nil
	}
}

func (f *fakeExtraDiskAPI) checkAllConfigured() resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		f.mu.Lock()
		defer f.mu.Unlock()
		for _, node := range f.nodes {
			if !node.Configured {
				return fmt.Errorf("expected create to wait until all nodes are configured, %s is not", node.Name)
			}
		}
		return nil
	}
}

func extraDiskUnitTest(t *testing.T, steps []resource.TestStep, checkDestroy resource.TestCheckFunc) {
	resource.UnitTest(t, resource.TestCase{
		ProtoV5ProviderFactories: muxProviderFactories(http.DefaultClient),
		Steps:                    steps,
		CheckDestroy:             checkDestroy,
	})
}

func extraDiskResourceConfig(baseURL, attributes string) string {
	return fmt.Sprintf(`
provider "cloudamqp" {
  apikey  = "test"
  baseurl = %q
}

resource "cloudamqp_extra_disk_size" "disk" {
  instance_id = %d
  sleep       = 1
%s
}
`, baseURL, extraDiskTestInstanceID, attributes)
}

const extraDiskResourceName = "cloudamqp_extra_disk_size.disk"

var extraDiskPath = fmt.Sprintf("/api/instances/%d/disk", extraDiskTestInstanceID)

func extraDiskRequest(size int, allowDowntime bool) string {
	return fmt.Sprintf(`PUT %s {"allow_downtime":%t,"extra_disk_size":%d}`, extraDiskPath, allowDowntime, size)
}

// TestExtraDiskSize_Create: create resizes the disk, waits until all nodes are configured and saves
// the nodes. Destroy only removes the resource from the state, the backend has no delete route.
func TestExtraDiskSize_Create(t *testing.T) {
	t.Parallel()
	fake, server := newFakeExtraDiskAPI(t, 3)
	fake.resizeTime = 2
	config := extraDiskResourceConfig(server.URL, `  extra_disk_size = 25`)

	extraDiskUnitTest(t, []resource.TestStep{
		{
			Config: config,
			Check: resource.ComposeAggregateTestCheckFunc(
				fake.checkRequests(extraDiskRequest(25, false)),
				fake.checkAllConfigured(),
				resource.TestCheckResourceAttr(extraDiskResourceName, "id", fmt.Sprint(extraDiskTestInstanceID)),
				resource.TestCheckResourceAttr(extraDiskResourceName, "instance_id", fmt.Sprint(extraDiskTestInstanceID)),
				resource.TestCheckResourceAttr(extraDiskResourceName, "extra_disk_size", "25"),
				resource.TestCheckResourceAttr(extraDiskResourceName, "allow_downtime", "false"),
				resource.TestCheckResourceAttr(extraDiskResourceName, "sleep", "1"),
				resource.TestCheckResourceAttr(extraDiskResourceName, "timeout", "1800"),
				resource.TestCheckResourceAttr(extraDiskResourceName, "nodes.#", "3"),
				resource.TestCheckResourceAttr(extraDiskResourceName, "nodes.0.name", "test-node-01"),
				resource.TestCheckResourceAttr(extraDiskResourceName, "nodes.0.disk_size", "10"),
				resource.TestCheckResourceAttr(extraDiskResourceName, "nodes.0.additional_disk_size", "25"),
				resource.TestCheckResourceAttr(extraDiskResourceName, "nodes.2.name", "test-node-03"),
				resource.TestCheckResourceAttr(extraDiskResourceName, "nodes.2.additional_disk_size", "25"),
			),
		},
		{
			Config:   config,
			PlanOnly: true,
		},
	}, fake.checkRequests(extraDiskRequest(25, false)))
}

// TestExtraDiskSize_AllowDowntime: allow_downtime is sent with the resize.
func TestExtraDiskSize_AllowDowntime(t *testing.T) {
	t.Parallel()
	fake, server := newFakeExtraDiskAPI(t, 1)

	extraDiskUnitTest(t, []resource.TestStep{
		{
			Config: extraDiskResourceConfig(server.URL, `
  extra_disk_size = 50
  allow_downtime  = true
`),
			Check: resource.ComposeAggregateTestCheckFunc(
				fake.checkRequests(extraDiskRequest(50, true)),
				resource.TestCheckResourceAttr(extraDiskResourceName, "allow_downtime", "true"),
			),
		},
	}, nil)
}

// TestExtraDiskSize_ChangeSize: a new size replaces the resource, which resizes the disk again.
func TestExtraDiskSize_ChangeSize(t *testing.T) {
	t.Parallel()
	fake, server := newFakeExtraDiskAPI(t, 1)

	extraDiskUnitTest(t, []resource.TestStep{
		{
			Config: extraDiskResourceConfig(server.URL, `  extra_disk_size = 25`),
		},
		{
			Config: extraDiskResourceConfig(server.URL, `  extra_disk_size = 50`),
			Check: resource.ComposeAggregateTestCheckFunc(
				fake.checkRequests(extraDiskRequest(25, false), extraDiskRequest(50, false)),
				fake.checkAllConfigured(),
				resource.TestCheckResourceAttr(extraDiskResourceName, "extra_disk_size", "50"),
				resource.TestCheckResourceAttr(extraDiskResourceName, "nodes.0.additional_disk_size", "50"),
			),
		},
	}, nil)
}

// TestExtraDiskSize_NoChanges: when the disk already has the size, the API answers "No changes"
// and create finishes without waiting. This is also how a new apply recovers after a timeout.
func TestExtraDiskSize_NoChanges(t *testing.T) {
	t.Parallel()
	fake, server := newFakeExtraDiskAPI(t, 1)
	fake.nodes[0].AdditionalDiskSize = 25

	extraDiskUnitTest(t, []resource.TestStep{
		{
			Config: extraDiskResourceConfig(server.URL, `  extra_disk_size = 25`),
			Check: resource.ComposeAggregateTestCheckFunc(
				fake.checkRequests(extraDiskRequest(25, false)),
				resource.TestCheckResourceAttr(extraDiskResourceName, "nodes.0.additional_disk_size", "25"),
			),
		},
	}, nil)
}

// TestExtraDiskSize_ResizeError: an error from the API fails the create.
func TestExtraDiskSize_ResizeError(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		status int
		body   map[string]any
		want   string
	}{
		"downtime required": {
			status: http.StatusBadRequest,
			body: map[string]any{"error_code": 40008, "error": "Some servers require downtime to proceed " +
				"with the operation, to proceed set the option allow_downtime=true"},
			want: `set\s+the\s+option\s+allow_downtime=true`,
		},
		"resize in progress": {
			status: http.StatusConflict,
			body:   map[string]any{"error": "A disk resize is already in progress"},
			want:   `A\s+disk\s+resize\s+is\s+already\s+in\s+progress`,
		},
	} {
		// want uses \s+ between words, Terraform wraps long error lines
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			fake, server := newFakeExtraDiskAPI(t, 1)
			fake.failWrite = tc.body
			fake.failStatus = tc.status

			extraDiskUnitTest(t, []resource.TestStep{
				{
					Config:      extraDiskResourceConfig(server.URL, `  extra_disk_size = 25`),
					ExpectError: regexp.MustCompile(tc.want),
				},
			}, nil)
		})
	}
}

// TestExtraDiskSize_NoSleep: sleep = 0 is accepted like SDK v2. Resize retries keep no pause, but
// the wait for nodes still pauses a second between polls, it can run for 3 hours.
func TestExtraDiskSize_NoSleep(t *testing.T) {
	t.Parallel()
	fake, server := newFakeExtraDiskAPI(t, 1)
	fake.resizeTime = 2
	config := fmt.Sprintf(`
provider "cloudamqp" {
  apikey  = "test"
  baseurl = %q
}

resource "cloudamqp_extra_disk_size" "disk" {
  instance_id     = %d
  extra_disk_size = 25
  sleep           = 0
}
`, server.URL, extraDiskTestInstanceID)

	extraDiskUnitTest(t, []resource.TestStep{
		{
			Config: config,
			Check: resource.ComposeAggregateTestCheckFunc(
				fake.checkRequests(extraDiskRequest(25, false)),
				fake.checkAllConfigured(),
				resource.TestCheckResourceAttr(extraDiskResourceName, "sleep", "0"),
				func(_ *terraform.State) error {
					fake.mu.Lock()
					defer fake.mu.Unlock()
					for i := 1; i < len(fake.waitPolls); i++ {
						if gap := fake.waitPolls[i].Sub(fake.waitPolls[i-1]); gap < 900*time.Millisecond {
							return fmt.Errorf("expected at least 1s between node polls, got %s", gap)
						}
					}
					return nil
				},
			),
		},
	}, nil)
}

// TestExtraDiskSize_TimeoutOnlyLimitsResize: timeout limits the resize request and its retries, the
// wait for all nodes to be configured is not limited by it.
func TestExtraDiskSize_TimeoutOnlyLimitsResize(t *testing.T) {
	t.Parallel()

	t.Run("resize request", func(t *testing.T) {
		t.Parallel()
		fake, server := newFakeExtraDiskAPI(t, 1)
		// Retried until the timeout, like a backend that does not answer in time
		fake.failWrite = map[string]any{"error_code": 40099, "error": "Timeout talking to backend"}

		extraDiskUnitTest(t, []resource.TestStep{
			{
				Config: extraDiskResourceConfig(server.URL, `
  extra_disk_size = 25
  timeout         = 2
`),
				ExpectError: regexp.MustCompile(`context\s+deadline\s+exceeded`),
			},
		}, nil)
	})

	t.Run("wait for nodes", func(t *testing.T) {
		t.Parallel()
		fake, server := newFakeExtraDiskAPI(t, 1)
		fake.resizeTime = 3

		extraDiskUnitTest(t, []resource.TestStep{
			{
				Config: extraDiskResourceConfig(server.URL, `
  extra_disk_size = 25
  timeout         = 1
`),
				Check: resource.ComposeAggregateTestCheckFunc(
					fake.checkRequests(extraDiskRequest(25, false)),
					fake.checkAllConfigured(),
				),
			},
		}, nil)
	})
}

// TestExtraDiskSize_OnlyOptionsChanged: changing allow_downtime, sleep or timeout updates the state
// without a resize request, they only matter for the next resize.
func TestExtraDiskSize_OnlyOptionsChanged(t *testing.T) {
	t.Parallel()
	fake, server := newFakeExtraDiskAPI(t, 1)
	changed := extraDiskResourceConfig(server.URL, `
  extra_disk_size = 25
  allow_downtime  = true
  timeout         = 600
`)

	extraDiskUnitTest(t, []resource.TestStep{
		{
			Config: extraDiskResourceConfig(server.URL, `  extra_disk_size = 25`),
		},
		{
			Config: changed,
			Check: resource.ComposeAggregateTestCheckFunc(
				fake.checkRequests(extraDiskRequest(25, false)),
				resource.TestCheckResourceAttr(extraDiskResourceName, "allow_downtime", "true"),
				resource.TestCheckResourceAttr(extraDiskResourceName, "timeout", "600"),
				resource.TestCheckResourceAttr(extraDiskResourceName, "id", fmt.Sprint(extraDiskTestInstanceID)),
				resource.TestCheckResourceAttr(extraDiskResourceName, "nodes.#", "1"),
				resource.TestCheckResourceAttr(extraDiskResourceName, "nodes.0.additional_disk_size", "25"),
			),
		},
		{
			Config:   changed,
			PlanOnly: true,
		},
	}, nil)
}

// TestExtraDiskSize_InstanceGone: when the instance is deleted outside of Terraform, the resource is
// removed from the state and the plan creates it again.
func TestExtraDiskSize_InstanceGone(t *testing.T) {
	t.Parallel()
	fake, server := newFakeExtraDiskAPI(t, 1)

	extraDiskUnitTest(t, []resource.TestStep{
		{
			Config: extraDiskResourceConfig(server.URL, `  extra_disk_size = 25`),
		},
		{
			PreConfig: func() {
				fake.mu.Lock()
				defer fake.mu.Unlock()
				fake.gone = true
			},
			RefreshState: true,
			Check: func(s *terraform.State) error {
				if _, ok := s.RootModule().Resources[extraDiskResourceName]; ok {
					return fmt.Errorf("expected %s to be removed from the state", extraDiskResourceName)
				}
				return nil
			},
			ExpectNonEmptyPlan: true,
		},
	}, nil)
}

// TestExtraDiskSize_Aborted: an aborted resize marks all nodes as configured but keeps their old
// size. Create fails instead of saving a size the nodes do not have.
func TestExtraDiskSize_Aborted(t *testing.T) {
	t.Parallel()
	fake, server := newFakeExtraDiskAPI(t, 2)
	fake.abort = true

	extraDiskUnitTest(t, []resource.TestStep{
		{
			Config: extraDiskResourceConfig(server.URL, `  extra_disk_size = 50`),
			ExpectError: regexp.MustCompile(`requested\s+extra_disk_size\s+50,\s+but\s+node\s+test-node-01\s+has\s+0,` +
				`\s+node\s+test-node-02\s+has\s+0`),
		},
	}, nil)

	if err := fake.checkAllConfigured()(nil); err != nil {
		t.Error(err)
	}
}

// TestExtraDiskSize_ReadRetry: a 503 during refresh is retried instead of failing the plan.
func TestExtraDiskSize_ReadRetry(t *testing.T) {
	t.Parallel()
	fake, server := newFakeExtraDiskAPI(t, 1)
	config := extraDiskResourceConfig(server.URL, `  extra_disk_size = 25`)

	extraDiskUnitTest(t, []resource.TestStep{
		{
			Config: config,
		},
		{
			PreConfig: func() {
				fake.mu.Lock()
				defer fake.mu.Unlock()
				fake.readErrors = 1
			},
			Config:   config,
			PlanOnly: true,
		},
	}, nil)
}

// TestExtraDiskSize_CreateInstanceGone: the resize and the wait pass on 404, create fails instead
// of saving a resize that could not be verified.
func TestExtraDiskSize_CreateInstanceGone(t *testing.T) {
	t.Parallel()
	fake, server := newFakeExtraDiskAPI(t, 1)
	fake.gone = true

	extraDiskUnitTest(t, []resource.TestStep{
		{
			Config:      extraDiskResourceConfig(server.URL, `  extra_disk_size = 25`),
			ExpectError: regexp.MustCompile(`instance\s+4567:\s+instance\s+not\s+found`),
		},
	}, nil)
}

// TestExtraDiskSize_ReadAfterWaitTimeout: the node read after the wait is limited by timeout, not by
// what is left of the 3 hour wait.
func TestExtraDiskSize_ReadAfterWaitTimeout(t *testing.T) {
	t.Parallel()
	fake, server := newFakeExtraDiskAPI(t, 1)
	fake.failDone = true

	extraDiskUnitTest(t, []resource.TestStep{
		{
			Config: extraDiskResourceConfig(server.URL, `
  extra_disk_size = 25
  timeout         = 2
`),
			ExpectError: regexp.MustCompile(`could\s+not\s+read\s+nodes\s+after\s+resize`),
		},
	}, nil)
}

// TestExtraDiskSize_ReadOldState: state written before v1.25.0 has no allow_downtime, sleep or
// timeout. Read fills in the defaults instead of using a timeout of 0. Calls Read directly, the
// test framework cannot write such a state.
func TestExtraDiskSize_ReadOldState(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	fake, server := newFakeExtraDiskAPI(t, 1)
	fake.nodes[0].AdditionalDiskSize = 25

	r := &extraDiskSizeResource{client: api.New(server.URL, "test", "test", http.DefaultClient)}
	var schemaResp fwresource.SchemaResponse
	r.Schema(ctx, fwresource.SchemaRequest{}, &schemaResp)

	state := tfsdk.State{
		Schema: schemaResp.Schema,
		Raw:    tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil),
	}
	for attr, value := range map[string]any{
		"id":              fmt.Sprint(extraDiskTestInstanceID),
		"instance_id":     int64(extraDiskTestInstanceID),
		"extra_disk_size": int64(25),
	} {
		if diags := state.SetAttribute(ctx, path.Root(attr), value); diags.HasError() {
			t.Fatalf("set %s: %v", attr, diags)
		}
	}

	resp := fwresource.ReadResponse{State: state}
	r.Read(ctx, fwresource.ReadRequest{State: state}, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("unexpected error: %v", resp.Diagnostics)
	}

	var got extraDiskSizeResourceModel
	if diags := resp.State.Get(ctx, &got); diags.HasError() {
		t.Fatalf("get state: %v", diags)
	}
	if got.AllowDowntime.ValueBool() || got.Sleep.ValueInt64() != 30 || got.Timeout.ValueInt64() != 1800 {
		t.Errorf("expected defaults allow_downtime=false sleep=30 timeout=1800, got %s %s %s",
			got.AllowDowntime, got.Sleep, got.Timeout)
	}
	if len(got.Nodes.Elements()) != 1 {
		t.Errorf("expected 1 node, got %s", got.Nodes)
	}
}

// TestExtraDiskSize_Validation: an unsupported size or a timeout below 1 fails the plan without
// calling the API.
func TestExtraDiskSize_Validation(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		attributes string
		want       string
	}{
		"unsupported size": {
			attributes: `  extra_disk_size = 30`,
			want:       `extra_disk_size\s+value\s+must\s+be\s+one\s+of`,
		},
		"timeout below 1": {
			attributes: "  extra_disk_size = 25\n  timeout         = 0\n",
			want:       `timeout\s+value\s+must\s+be\s+at\s+least\s+1`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			fake, server := newFakeExtraDiskAPI(t, 1)

			extraDiskUnitTest(t, []resource.TestStep{
				{
					Config:      extraDiskResourceConfig(server.URL, tc.attributes),
					ExpectError: regexp.MustCompile(tc.want),
				},
			}, nil)

			if err := fake.checkRequests()(nil); err != nil {
				t.Error(err)
			}
		})
	}
}
