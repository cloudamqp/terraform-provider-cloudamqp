---
layout: "cloudamqp"
page_title: "CloudAMQP: cloudamqp_extra_disk_size"
description: |-
  Resize the disk with extra storage capacity.
---

<!-- markdownlint-disable MD033 -->

# cloudamqp_extra_disk_size

This resource allows you to resize the disk with additional storage capacity.

***Before v1.25.0***: Only available for Amazon Web Services (AWS) without downtime.

***From v1.25.0***: Google Compute Engine (GCE) and Azure available.

Introducing a new optional argument called `allow_downtime`. Leaving it out or setting it to false will
proceed to try and resize the disk without downtime, available for *AWS*, *GCE* and *Azure*.

`allow_downtime` also makes it possible to circumvent the rate limit or shrink the disk.

| Cloud Platform        | allow_downtime=false | allow_downtime=true           | Possible to resize            |
|-----------------------|----------------------|-------------------------------|-------------------------------|
| amazon-web-services   | Expand current disk* | Try to expand, otherwise swap | 4 times in a rolling 24 hours |
| google-compute-engine | Expand current disk* | Try to expand, otherwise swap | 2 times in 4 hours            |
| azure-arm             | Expand current disk* | Expand current disk           | No time rate limit            |

*Preferred method to use.

-> **Note:** Due to restrictions from cloud providers, the number of resizes without downtime is
limited. See `Possible to resize` column above for the different cloud platforms. When the limit
is reached, a resize with `allow_downtime` set to false fails with an error that says when the next
resize is possible. With `allow_downtime` set to true the disk is swapped instead. A swap, for
example when shrinking the disk, starts a new count.

-> **Note:** Shrinking the disk will always need to swap the old disk to a new one and require
`allow_downtime` set to *true*.

~> **Warning:** Do not use this resource together with a `disk_auto_resize` alarm (see
`cloudamqp_alarm`) on the same instance. Both control the instance's additional disk size, so the
alarm can grow the disk out of band from Terraform. This resource does not refresh `extra_disk_size`
from the actual size, so the drift is invisible in the plan, but any change that re-applies this
resource will resize back to the declared value — which shrinks the disk (with downtime) if the
alarm has already grown it beyond that value. Manage the disk with either this resource or the
`disk_auto_resize` alarm, not both.

Pricing is available at [CloudAMQP]. Only available for dedicated subscription plans.

## Example Usage

<details>
  <summary>
    <b>
      <i>AWS extra disk size (before v1.25.0)</i>
    </b>
  </summary>

```hcl
# Configure CloudAMQP provider
provider "cloudamqp" {
  apikey = var.cloudamqp_customer_api_key
}

# Instance
resource "cloudamqp_instance" "instance" {
  name   = "Instance"
  plan   = "penguin-1"
  region = "amazon-web-services::us-west-2"
}

# Resize disk with 25 extra GB
resource "cloudamqp_extra_disk_size" "resize_disk" {
  instance_id     = cloudamqp_instance.instance.id
  extra_disk_size = 25
}

# Optional, refresh nodes info after disk resize by adding dependency
# to cloudamqp_extra_disk_size.resize_disk resource
data "cloudamqp_nodes" "nodes" {
  instance_id = cloudamqp_instance.instance.id

  depends_on = [
    cloudamqp_extra_disk_size.resize_disk,
  ]
}
```

</details>

<details>
  <summary>
    <b>
      <i>AWS extra disk size without downtime</i>
    </b>
  </summary>

```hcl
# Configure CloudAMQP provider
provider "cloudamqp" {
  apikey = var.cloudamqp_customer_api_key
}

# Instance
resource "cloudamqp_instance" "instance" {
  name   = "Instance"
  plan   = "penguin-1"
  region = "amazon-web-services::us-west-2"
}

# Resize disk with 25 extra GB, without downtime
resource "cloudamqp_extra_disk_size" "resize_disk" {
  instance_id     = cloudamqp_instance.instance.id
  extra_disk_size = 25
}

# Optional, refresh nodes info after disk resize by adding dependency
# to cloudamqp_extra_disk_size.resize_disk resource
data "cloudamqp_nodes" "nodes" {
  instance_id = cloudamqp_instance.instance.id

  depends_on = [
    cloudamqp_extra_disk_size.resize_disk,
  ]
}
```

</details>

<details>
  <summary>
    <b>
      <i>GCE extra disk size without downtime</i>
    </b>
  </summary>

```hcl
# Configure CloudAMQP provider
provider "cloudamqp" {
  apikey = var.cloudamqp_customer_api_key
}

# Instance
resource "cloudamqp_instance" "instance" {
  name   = "Instance"
  plan   = "penguin-1"
  region = "google-compute-engine::us-central1"
}

# Resize disk with 25 extra GB, without downtime
resource "cloudamqp_extra_disk_size" "resize_disk" {
  instance_id     = cloudamqp_instance.instance.id
  extra_disk_size = 25
}

# Optional, refresh nodes info after disk resize by adding dependency
# to cloudamqp_extra_disk_size.resize_disk resource
data "cloudamqp_nodes" "nodes" {
  instance_id = cloudamqp_instance.instance.id
  
  depends_on = [
    cloudamqp_extra_disk_size.resize_disk,
  ]
}
```

</details>

<details>
  <summary>
    <b>
      <i>Azure extra disk size without downtime</i>
    </b>
  </summary>

```hcl
# Configure CloudAMQP provider
provider "cloudamqp" {
  apikey = var.cloudamqp_customer_api_key
}

# Instance
resource "cloudamqp_instance" "instance" {
  name   = "Instance"
  plan   = "penguin-1"
  region = "azure-arm::centralus"
}

# Resize disk with 25 extra GB, with downtime
resource "cloudamqp_extra_disk_size" "resize_disk" {
  instance_id     = cloudamqp_instance.instance.id
  extra_disk_size = 25
}

# Optional, refresh nodes info after disk resize by adding dependency
# to cloudamqp_extra_disk_size.resize_disk resource
data "cloudamqp_nodes" "nodes" {
  instance_id = cloudamqp_instance.instance.id

  depends_on = [
    cloudamqp_extra_disk_size.resize_disk,
  ]
}
```

</details>

## Argument Reference

Changes to `instance_id` or `extra_disk_size` replace this resource. Changes to `allow_downtime`,
`sleep` or `timeout` only update the state, they are used by the next resize.

* `instance_id`     - (ForceNew/Required) The CloudAMQP instance ID.
* `extra_disk_size` - (ForceNew/Required) Extra disk size in GB. Supported values: 0, 25, 50, 100,
                        250, 500, 1000, 2000
* `allow_downtime`  - (Optional) When resizing the disk, allow cluster downtime if necessary.
                      Default set to false.
* `sleep`           - (Optional) Configurable sleep time in seconds between retries for resizing the
                      disk. Default set to 30 seconds.
* `timeout`         - (Optional) Configurable timeout time in seconds for the resize request and its
                      retries, and for reading the nodes. Default set to 1800 seconds. Waiting for all nodes to be configured
                      has its own limit, see [Resize time].

  ***Note:*** `allow_downtime`, `sleep`, `timeout` only available from [v1.25.0].

## Resize time

After the resize request, the resource waits until all nodes are configured, for up to 3 hours. A
disk swap copies all data to the new disk, one node at a time, so the time depends on how much data
is stored.

If the wait times out, the resize continues in the backend. The resource is not saved in the
state. The next apply sends the same size again, which the backend accepts without a new resize,
and waits for the nodes again.

## Aborted resize

The backend can abort a resize, for example:

* The cloud provider rate limit is hit during the resize, with `allow_downtime` set to false. The
  backend checks the limit before it starts, so this is rare.
* A shrink (needs `allow_downtime` set to true) where the stored data does not fit on the smaller
  disk.

The nodes then keep their old size, and the apply fails with an error that lists the size of each
node.

## Attributes Reference

All attributes are computed.

* `id`    - The identifier for this resource.
* `nodes` - An array of node information. Each `nodes` block consists of the fields documented below.

___

The `nodes` block consists of

* `name`                  - Name of the node.
* `disk_size`             - Subscription plan disk size
* `additional_disk_size`  - Additional added disk size

  ***Note:*** Total disk size = disk_size + additional_disk_size

## Dependency

This resource depends on CloudAMQP instance identifier, `cloudamqp_instance.instance.id`.

## Import

Not possible to import this resource.

[CloudAMQP]: https://www.cloudamqp.com/
[Resize time]: #resize-time
[v1.25.0]: https://github.com/cloudamqp/terraform-provider-cloudamqp/releases/tag/v1.25.0
