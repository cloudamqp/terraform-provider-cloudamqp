---
layout: "cloudamqp"
page_title: "CloudAMQP: data source cloudamqp_alarms"
description: |-
  Get a list of pre-defined or created alarms.
---

<!-- markdownlint-disable MD033 -->

# cloudamqp_alarms

Use this data source to retrieve a list of default or created alarms.

## Example Usage

```hcl
data "cloudamqp_alarms" "queue_alarms" {
  instance_id = cloudamqp_instance.instance.id
  type        = "queue"
}
```

## Argument Reference

* `instance_id` - (Required) The CloudAMQP instance identifier.
* `type`        - (Optional) The alarm type to filter for. Supported
                  [alarm types](#alarm-types).

## Attributes Reference

All attributes are computed.

* `id`     - The identifier for this data source. Formatted as `<instance_id>.alarms`, or
             `<instance_id>.<type>.alarms` when `type` is set.
* `alarms` - List of alarms (see [below for nested schema](#nestedatt--alarms))

<a id="nestedatt--alarms"></a>

### Nested Schema for `alarms`

Attributes that do not apply to the alarm type are `0` or empty, except `allow_downtime` and
`max_disk_size` that are `null`.

* `alarm_id`            - The alarm identifier.
* `type`                - The type of the alarm.
* `enabled`             - Enable/disable status of the alarm.
* `value_threshold`     - The value threshold that triggers the alarm.
* `reminder_interval`   - The reminder interval (in seconds) to resend the alarm if not resolved.
                          Set to 0 for no reminders.
* `time_threshold`      - The time interval (in seconds) the `value_threshold` should be active
                          before triggering an alarm.
* `queue_regex`         - Regular expression for which queue to check.
* `vhost_regex`         - Regular expression for which vhost to check.
* `recipients`          - Identifiers for recipients to be notified.
* `message_type`        - Message type `(total, unacked, ready)` used by queue alarm type.

Specific attributes for `disk` and `disk_auto_resize` alarms

* `value_calculation`   - Disk value threshold calculation, `(fixed, percentage)` of disk space
                          remaining.
* `allow_downtime`      - For `disk_auto_resize`, whether the resize may proceed even if it requires
                          brief downtime.
* `max_disk_size`       - For `disk_auto_resize`, the maximum additional disk size (in GiB) to resize
                          up to. Not set means up to the largest size (2000 GiB).

## Dependency

This data source depends on CloudAMQP instance identifier, `cloudamqp_instance.instance.id`.

## Alarm Types

`cpu, memory, disk, disk_auto_resize, queue, connection, flow, consumer, netsplit, server_unreachable, notice`
