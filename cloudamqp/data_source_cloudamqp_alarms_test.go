package cloudamqp

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
)

// TestAccAlarmsDataSource_Basic: List all alarms and alarms of one type for an instance. The
// disk_auto_resize alarm covers allow_downtime and max_disk_size.
func TestAccAlarmsDataSource_Basic(t *testing.T) {
	t.Parallel()

	var (
		instanceResourceName  = "cloudamqp_instance.instance"
		allAlarmsDataSource   = "data.cloudamqp_alarms.all"
		queueAlarmsDataSource = "data.cloudamqp_alarms.queue"
		resizeAlarmDataSource = "data.cloudamqp_alarms.disk_auto_resize"

		config = `
			resource "cloudamqp_instance" "instance" {
				name   = "TestAccAlarmsDataSource_Basic"
				plan   = "bunny-1"
				region = "amazon-web-services::us-east-1"
				tags   = ["vcr-test"]
			}

			data "cloudamqp_notification" "default_recipient" {
				instance_id = cloudamqp_instance.instance.id
				name        = "Default"
			}

			resource "cloudamqp_alarm" "queue" {
				instance_id       = cloudamqp_instance.instance.id
				type              = "queue"
				enabled           = false
				value_threshold   = 100
				time_threshold    = 120
				reminder_interval = 600
				vhost_regex       = "prod.*"
				queue_regex       = "orders"
				message_type      = "ready"
				recipients        = [data.cloudamqp_notification.default_recipient.id]
			}

			resource "cloudamqp_alarm" "disk_auto_resize" {
				instance_id       = cloudamqp_instance.instance.id
				type              = "disk_auto_resize"
				enabled           = true
				time_threshold    = 600
				value_threshold   = 5
				value_calculation = "percentage"
				allow_downtime    = true
				max_disk_size     = 500
				recipients        = [data.cloudamqp_notification.default_recipient.id]

				# VCR matches on method and path, so the POSTs must run in a fixed order
				depends_on = [cloudamqp_alarm.queue]
			}

			data "cloudamqp_alarms" "all" {
				instance_id = cloudamqp_instance.instance.id
				depends_on  = [cloudamqp_alarm.disk_auto_resize]
			}

			data "cloudamqp_alarms" "queue" {
				instance_id = cloudamqp_instance.instance.id
				type        = "queue"
				depends_on  = [cloudamqp_alarm.disk_auto_resize]
			}

			data "cloudamqp_alarms" "disk_auto_resize" {
				instance_id = cloudamqp_instance.instance.id
				type        = "disk_auto_resize"
				depends_on  = [cloudamqp_alarm.disk_auto_resize]
			}
		`
	)

	cloudamqpResourceTest(t, resource.TestCase{
		PreCheck: func() { testAccPreCheck(t) },
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(instanceResourceName, "name", "TestAccAlarmsDataSource_Basic"),
					// Default alarms plus the queue alarm
					resource.TestCheckResourceAttrPair(allAlarmsDataSource, "instance_id", instanceResourceName, "id"),
					resource.TestCheckResourceAttrSet(allAlarmsDataSource, "id"),
					resource.TestCheckTypeSetElemNestedAttrs(allAlarmsDataSource, "alarms.*", map[string]string{
						"type":         "queue",
						"queue_regex":  "orders",
						"message_type": "ready",
					}),
					resource.TestCheckTypeSetElemNestedAttrs(allAlarmsDataSource, "alarms.*", map[string]string{
						"type": "notice",
					}),
					resource.TestCheckTypeSetElemNestedAttrs(allAlarmsDataSource, "alarms.*", map[string]string{
						"type":          "disk_auto_resize",
						"max_disk_size": "500",
					}),
					// Only the queue alarm
					resource.TestCheckResourceAttr(queueAlarmsDataSource, "type", "queue"),
					resource.TestCheckResourceAttr(queueAlarmsDataSource, "alarms.#", "1"),
					resource.TestCheckResourceAttrPair(queueAlarmsDataSource, "alarms.0.alarm_id", "cloudamqp_alarm.queue", "id"),
					resource.TestCheckResourceAttr(queueAlarmsDataSource, "alarms.0.type", "queue"),
					resource.TestCheckResourceAttr(queueAlarmsDataSource, "alarms.0.enabled", "false"),
					resource.TestCheckResourceAttr(queueAlarmsDataSource, "alarms.0.value_threshold", "100"),
					resource.TestCheckResourceAttr(queueAlarmsDataSource, "alarms.0.value_calculation", ""),
					resource.TestCheckResourceAttr(queueAlarmsDataSource, "alarms.0.time_threshold", "120"),
					resource.TestCheckResourceAttr(queueAlarmsDataSource, "alarms.0.reminder_interval", "600"),
					resource.TestCheckResourceAttr(queueAlarmsDataSource, "alarms.0.vhost_regex", "prod.*"),
					resource.TestCheckResourceAttr(queueAlarmsDataSource, "alarms.0.queue_regex", "orders"),
					resource.TestCheckResourceAttr(queueAlarmsDataSource, "alarms.0.message_type", "ready"),
					resource.TestCheckResourceAttr(queueAlarmsDataSource, "alarms.0.recipients.#", "1"),
					resource.TestCheckResourceAttrPair(queueAlarmsDataSource, "alarms.0.recipients.0",
						"data.cloudamqp_notification.default_recipient", "id"),
					resource.TestCheckNoResourceAttr(queueAlarmsDataSource, "alarms.0.allow_downtime"),
					resource.TestCheckNoResourceAttr(queueAlarmsDataSource, "alarms.0.max_disk_size"),
					// Only the disk_auto_resize alarm
					resource.TestCheckResourceAttr(resizeAlarmDataSource, "alarms.#", "1"),
					resource.TestCheckResourceAttrPair(resizeAlarmDataSource, "alarms.0.alarm_id",
						"cloudamqp_alarm.disk_auto_resize", "id"),
					resource.TestCheckResourceAttr(resizeAlarmDataSource, "alarms.0.value_calculation", "percentage"),
					resource.TestCheckResourceAttr(resizeAlarmDataSource, "alarms.0.allow_downtime", "true"),
					resource.TestCheckResourceAttr(resizeAlarmDataSource, "alarms.0.max_disk_size", "500"),
				),
			},
		},
	})
}
