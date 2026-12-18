package cloudamqp

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
)

// TestAccAlarmsDataSource_Basic: List all alarms and alarms of one type for an instance.
func TestAccAlarmsDataSource_Basic(t *testing.T) {
	t.Parallel()

	var (
		instanceResourceName  = "cloudamqp_instance.instance"
		allAlarmsDataSource   = "data.cloudamqp_alarms.all"
		queueAlarmsDataSource = "data.cloudamqp_alarms.queue"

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

			data "cloudamqp_alarms" "all" {
				instance_id = cloudamqp_instance.instance.id
				depends_on  = [cloudamqp_alarm.queue]
			}

			data "cloudamqp_alarms" "queue" {
				instance_id = cloudamqp_instance.instance.id
				type        = "queue"
				depends_on  = [cloudamqp_alarm.queue]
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
				),
			},
		},
	})
}
