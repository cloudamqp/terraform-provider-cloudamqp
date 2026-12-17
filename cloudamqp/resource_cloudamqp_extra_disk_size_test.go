package cloudamqp

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
)

// TestAccExtraDiskSize_AWS_Basic: Add extra disk size to an instance hosted in AWS.
func TestAccExtraDiskSize_AWS_Basic(t *testing.T) {
	t.Parallel()

	var (
		instanceResourceName  = "cloudamqp_instance.instance"
		extraDiskResourceName = "cloudamqp_extra_disk_size.resize_disk"
		dataNodesResourceName = "data.cloudamqp_nodes.nodes"

		config = `
			resource "cloudamqp_instance" "instance" {
				name   = "TestAccExtraDiskSize_AWS_Basic"
				plan   = "bunny-1"
				region = "amazon-web-services::us-east-1"
				tags   = ["terraform"]
			}

			resource "cloudamqp_extra_disk_size" "resize_disk" {
				instance_id     = cloudamqp_instance.instance.id
				extra_disk_size = 25
				allow_downtime  = false
			}

			data "cloudamqp_nodes" "nodes" {
				instance_id = cloudamqp_instance.instance.id
				depends_on  = [cloudamqp_extra_disk_size.resize_disk]
			}
		`
	)

	cloudamqpResourceTest(t, resource.TestCase{
		PreCheck: func() { testAccPreCheck(t) },
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(instanceResourceName, "name", "TestAccExtraDiskSize_AWS_Basic"),
					resource.TestCheckResourceAttr(dataNodesResourceName, "nodes.#", "1"),
					resource.TestCheckResourceAttr(dataNodesResourceName, "nodes.0.disk_size", "10"),
					resource.TestCheckResourceAttr(dataNodesResourceName, "nodes.0.additional_disk_size", "25"),
				),
			},
			{
				// Resize again with the same size, the API answers "No changes"
				Config: config,
				Taint:  []string{extraDiskResourceName},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(extraDiskResourceName, "extra_disk_size", "25"),
					resource.TestCheckResourceAttr(extraDiskResourceName, "nodes.0.additional_disk_size", "25"),
					resource.TestCheckResourceAttr(dataNodesResourceName, "nodes.0.additional_disk_size", "25"),
				),
			},
		},
	})
}

// TestAccExtraDiskSize_GCE_Basic: Add extra disk size to an instance hosted in Google.
func TestAccExtraDiskSize_GCE_Basic(t *testing.T) {
	t.Parallel()

	var (
		instanceResourceName  = "cloudamqp_instance.instance"
		dataNodesResourceName = "data.cloudamqp_nodes.nodes"
	)

	cloudamqpResourceTest(t, resource.TestCase{
		PreCheck: func() { testAccPreCheck(t) },
		Steps: []resource.TestStep{
			{
				Config: `
					resource "cloudamqp_instance" "instance" {
						name   = "TestAccExtraDiskSize_GCE_Basic"
						plan   = "bunny-1"
						region = "google-compute-engine::us-east1"
						tags   = ["terraform"]
					}

					resource "cloudamqp_extra_disk_size" "resize_disk" {
						instance_id     = cloudamqp_instance.instance.id
						extra_disk_size = 25
						allow_downtime  = false
					}

					data "cloudamqp_nodes" "nodes" {
						instance_id = cloudamqp_instance.instance.id
						depends_on  = [cloudamqp_extra_disk_size.resize_disk]
					}
				`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(instanceResourceName, "name", "TestAccExtraDiskSize_GCE_Basic"),
					resource.TestCheckResourceAttr(dataNodesResourceName, "nodes.#", "1"),
					resource.TestCheckResourceAttr(dataNodesResourceName, "nodes.0.disk_size", "20"),
					resource.TestCheckResourceAttr(dataNodesResourceName, "nodes.0.additional_disk_size", "25"),
				),
			},
		},
	})
}

// TestAccExtraDiskSize_Azure_Basic: Add extra disk size to an instance hosted in Azure.
func TestAccExtraDiskSize_Azure_Basic(t *testing.T) {
	var (
		instanceResourceName  = "cloudamqp_instance.instance"
		dataNodesResourceName = "data.cloudamqp_nodes.nodes"
	)

	cloudamqpResourceTest(t, resource.TestCase{
		PreCheck: func() { testAccPreCheck(t) },
		Steps: []resource.TestStep{
			{
				Config: `
					resource "cloudamqp_instance" "instance" {
						name   = "TestAccExtraDiskSize_Azure_Basic"
						plan   = "bunny-1"
						region = "azure-arm::eastus"
						tags   = ["terraform"]
					}

					resource "cloudamqp_extra_disk_size" "resize_disk" {
						instance_id     = cloudamqp_instance.instance.id
						extra_disk_size = 25
						allow_downtime  = true
					}

					data "cloudamqp_nodes" "nodes" {
						instance_id = cloudamqp_instance.instance.id
						depends_on  = [cloudamqp_extra_disk_size.resize_disk]
					}
				`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(instanceResourceName, "name", "TestAccExtraDiskSize_Azure_Basic"),
					resource.TestCheckResourceAttr(dataNodesResourceName, "nodes.#", "1"),
					resource.TestCheckResourceAttr(dataNodesResourceName, "nodes.0.disk_size", "8"),
					resource.TestCheckResourceAttr(dataNodesResourceName, "nodes.0.additional_disk_size", "25"),
				),
			},
		},
	})
}
