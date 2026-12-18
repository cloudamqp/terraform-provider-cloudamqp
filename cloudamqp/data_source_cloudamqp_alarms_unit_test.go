package cloudamqp

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
)

// Unit tests for the cloudamqp_alarms data source against a fake CloudAMQP API. Like the real
// API, fields that do not apply to an alarm type are left out of the response.

const (
	alarmsTestInstanceID = 5678
	alarmsDataSourceName = "data.cloudamqp_alarms.alarms"
)

type fakeAlarmsAPI struct {
	mu       sync.Mutex
	requests int

	alarms    []map[string]any
	gone      bool           // the instance is deleted, everything responds 404
	failRead  map[string]any // body of a 400 response to the alarm list
	busy      int            // number of 503 responses before the alarm list succeeds
	fakePaths []string
}

func newFakeAlarmsAPI(t *testing.T) (*fakeAlarmsAPI, *httptest.Server) {
	fake := &fakeAlarmsAPI{alarms: []map[string]any{
		{"id": 1, "type": "cpu", "enabled": true, "reminder_interval": 600, "value_threshold": 90,
			"time_threshold": 600, "recipients": []int{11, 12}},
		{"id": 2, "type": "notice", "enabled": true, "recipients": []int{11}},
		{"id": 3, "type": "queue", "enabled": false, "reminder_interval": 0, "value_threshold": 100,
			"time_threshold": 120, "vhost_regex": "prod.*", "queue_regex": "orders", "message_type": "ready",
			"recipients": []int{12}},
		{"id": 4, "type": "disk", "enabled": true, "value_threshold": 5, "value_calculation": "percentage",
			"time_threshold": 600, "recipients": []int{}},
		{"id": 5, "type": "cpu", "enabled": false, "value_threshold": 80, "time_threshold": 300},
		{"id": 6, "type": "disk_auto_resize", "enabled": true, "value_threshold": 10, "value_calculation": "percentage",
			"time_threshold": 600, "allow_downtime": true, "max_disk_size": 500, "recipients": []int{11}},
	}}
	server := httptest.NewServer(http.HandlerFunc(fake.handle))
	t.Cleanup(server.Close)
	return fake, server
}

func (f *fakeAlarmsAPI) handle(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()

	w.Header().Set("Content-Type", "application/json")
	f.requests++
	f.fakePaths = append(f.fakePaths, r.Method+" "+r.URL.Path)

	if f.gone {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "instance not found"})
		return
	}

	switch {
	case r.Method == http.MethodGet && r.URL.Path == fmt.Sprintf("/api/instances/%d/alarms", alarmsTestInstanceID):
		if f.busy > 0 {
			f.busy--
			writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "service unavailable"})
			return
		}
		if f.failRead != nil {
			writeJSON(w, http.StatusBadRequest, f.failRead)
			return
		}
		writeJSON(w, http.StatusOK, f.alarms)
	default:
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "not found"})
	}
}

func alarmsDataSourceConfig(baseURL, attributes string) string {
	return fmt.Sprintf(`
provider "cloudamqp" {
  apikey  = "test"
  baseurl = %q
}

data "cloudamqp_alarms" "alarms" {
  instance_id = %d
  %s
}
`, baseURL, alarmsTestInstanceID, attributes)
}

func alarmsUnitTest(t *testing.T, steps []resource.TestStep) {
	resource.UnitTest(t, resource.TestCase{
		ProtoV5ProviderFactories: muxProviderFactories(http.DefaultClient),
		Steps:                    steps,
	})
}

// TestAlarmsDataSource_All: all alarms are listed in API order. Fields left out by the API are
// stored as zero values, except allow_downtime and max_disk_size that stay null.
func TestAlarmsDataSource_All(t *testing.T) {
	t.Parallel()
	_, server := newFakeAlarmsAPI(t)

	alarmsUnitTest(t, []resource.TestStep{
		{
			Config: alarmsDataSourceConfig(server.URL, ""),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(alarmsDataSourceName, "id", fmt.Sprintf("%d.alarms", alarmsTestInstanceID)),
				resource.TestCheckResourceAttr(alarmsDataSourceName, "instance_id", fmt.Sprint(alarmsTestInstanceID)),
				resource.TestCheckNoResourceAttr(alarmsDataSourceName, "type"),
				resource.TestCheckResourceAttr(alarmsDataSourceName, "alarms.#", "6"),
				// All fields set
				resource.TestCheckResourceAttr(alarmsDataSourceName, "alarms.2.alarm_id", "3"),
				resource.TestCheckResourceAttr(alarmsDataSourceName, "alarms.2.type", "queue"),
				resource.TestCheckResourceAttr(alarmsDataSourceName, "alarms.2.enabled", "false"),
				resource.TestCheckResourceAttr(alarmsDataSourceName, "alarms.2.reminder_interval", "0"),
				resource.TestCheckResourceAttr(alarmsDataSourceName, "alarms.2.value_threshold", "100"),
				resource.TestCheckResourceAttr(alarmsDataSourceName, "alarms.2.time_threshold", "120"),
				resource.TestCheckResourceAttr(alarmsDataSourceName, "alarms.2.vhost_regex", "prod.*"),
				resource.TestCheckResourceAttr(alarmsDataSourceName, "alarms.2.queue_regex", "orders"),
				resource.TestCheckResourceAttr(alarmsDataSourceName, "alarms.2.message_type", "ready"),
				resource.TestCheckResourceAttr(alarmsDataSourceName, "alarms.2.recipients.#", "1"),
				resource.TestCheckResourceAttr(alarmsDataSourceName, "alarms.2.recipients.0", "12"),
				resource.TestCheckResourceAttr(alarmsDataSourceName, "alarms.3.value_calculation", "percentage"),
				// Fields left out by the API
				resource.TestCheckResourceAttr(alarmsDataSourceName, "alarms.1.alarm_id", "2"),
				resource.TestCheckResourceAttr(alarmsDataSourceName, "alarms.1.type", "notice"),
				resource.TestCheckResourceAttr(alarmsDataSourceName, "alarms.1.reminder_interval", "0"),
				resource.TestCheckResourceAttr(alarmsDataSourceName, "alarms.1.value_threshold", "0"),
				resource.TestCheckResourceAttr(alarmsDataSourceName, "alarms.1.value_calculation", ""),
				resource.TestCheckResourceAttr(alarmsDataSourceName, "alarms.1.time_threshold", "0"),
				resource.TestCheckResourceAttr(alarmsDataSourceName, "alarms.1.vhost_regex", ""),
				resource.TestCheckResourceAttr(alarmsDataSourceName, "alarms.1.queue_regex", ""),
				resource.TestCheckResourceAttr(alarmsDataSourceName, "alarms.1.message_type", ""),
				resource.TestCheckResourceAttr(alarmsDataSourceName, "alarms.4.recipients.#", "0"),
				resource.TestCheckNoResourceAttr(alarmsDataSourceName, "alarms.1.allow_downtime"),
				resource.TestCheckNoResourceAttr(alarmsDataSourceName, "alarms.1.max_disk_size"),
				resource.TestCheckNoResourceAttr(alarmsDataSourceName, "alarms.3.allow_downtime"),
				resource.TestCheckNoResourceAttr(alarmsDataSourceName, "alarms.3.max_disk_size"),
				// Disk auto resize fields
				resource.TestCheckResourceAttr(alarmsDataSourceName, "alarms.5.type", "disk_auto_resize"),
				resource.TestCheckResourceAttr(alarmsDataSourceName, "alarms.5.allow_downtime", "true"),
				resource.TestCheckResourceAttr(alarmsDataSourceName, "alarms.5.max_disk_size", "500"),
			),
		},
	})
}

// TestAlarmsDataSource_FilterType: type only keeps alarms of that type and is part of the id.
func TestAlarmsDataSource_FilterType(t *testing.T) {
	t.Parallel()
	_, server := newFakeAlarmsAPI(t)

	alarmsUnitTest(t, []resource.TestStep{
		{
			Config: alarmsDataSourceConfig(server.URL, `type = "cpu"`),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(alarmsDataSourceName, "id", fmt.Sprintf("%d.cpu.alarms", alarmsTestInstanceID)),
				resource.TestCheckResourceAttr(alarmsDataSourceName, "type", "cpu"),
				resource.TestCheckResourceAttr(alarmsDataSourceName, "alarms.#", "2"),
				resource.TestCheckResourceAttr(alarmsDataSourceName, "alarms.0.alarm_id", "1"),
				resource.TestCheckResourceAttr(alarmsDataSourceName, "alarms.0.recipients.#", "2"),
				resource.TestCheckResourceAttr(alarmsDataSourceName, "alarms.1.alarm_id", "5"),
				resource.TestCheckResourceAttr(alarmsDataSourceName, "alarms.1.enabled", "false"),
			),
		},
	})
}

// TestAlarmsDataSource_FilterNoMatch: a type without alarms gives an empty list.
func TestAlarmsDataSource_FilterNoMatch(t *testing.T) {
	t.Parallel()
	_, server := newFakeAlarmsAPI(t)

	alarmsUnitTest(t, []resource.TestStep{
		{
			Config: alarmsDataSourceConfig(server.URL, `type = "netsplit"`),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(alarmsDataSourceName, "id", fmt.Sprintf("%d.netsplit.alarms", alarmsTestInstanceID)),
				resource.TestCheckResourceAttr(alarmsDataSourceName, "alarms.#", "0"),
			),
		},
	})
}

// TestAlarmsDataSource_InvalidType: an unknown type fails without calling the API.
func TestAlarmsDataSource_InvalidType(t *testing.T) {
	t.Parallel()
	fake, server := newFakeAlarmsAPI(t)

	alarmsUnitTest(t, []resource.TestStep{
		{
			Config:      alarmsDataSourceConfig(server.URL, `type = "unknown"`),
			ExpectError: regexp.MustCompile(`type[\s\S]*one\s+of`),
		},
	})

	fake.mu.Lock()
	defer fake.mu.Unlock()
	if fake.requests != 0 {
		t.Errorf("expected no requests, got %q", fake.fakePaths)
	}
}

// TestAlarmsDataSource_InstanceGone: when the instance is deleted, the API responds 404 and the
// list is empty. Keeps SDK v2 behavior: callWithRetry treats 404 as no data.
func TestAlarmsDataSource_InstanceGone(t *testing.T) {
	t.Parallel()
	fake, server := newFakeAlarmsAPI(t)
	fake.gone = true

	alarmsUnitTest(t, []resource.TestStep{
		{
			Config: alarmsDataSourceConfig(server.URL, ""),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(alarmsDataSourceName, "id", fmt.Sprintf("%d.alarms", alarmsTestInstanceID)),
				resource.TestCheckResourceAttr(alarmsDataSourceName, "alarms.#", "0"),
			),
		},
	})
}

// TestAlarmsDataSource_ReadError: an error from the API fails the read.
func TestAlarmsDataSource_ReadError(t *testing.T) {
	t.Parallel()
	fake, server := newFakeAlarmsAPI(t)
	fake.failRead = map[string]any{"error": "Instance is not ready"}

	alarmsUnitTest(t, []resource.TestStep{
		{
			Config:      alarmsDataSourceConfig(server.URL, ""),
			ExpectError: regexp.MustCompile(`Instance\s+is\s+not\s+ready`),
		},
	})
}

// TestAlarmsDataSource_RetryServiceUnavailable: a 503 is retried. callWithRetry only retries 503
// and 429 when the context has a deadline.
func TestAlarmsDataSource_RetryServiceUnavailable(t *testing.T) {
	t.Parallel()
	fake, server := newFakeAlarmsAPI(t)
	fake.busy = 1

	alarmsUnitTest(t, []resource.TestStep{
		{
			Config: alarmsDataSourceConfig(server.URL, ""),
			Check:  resource.TestCheckResourceAttr(alarmsDataSourceName, "alarms.#", "6"),
		},
	})
}
