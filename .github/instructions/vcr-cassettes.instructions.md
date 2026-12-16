---
applyTo: "test/fixtures/vcr/**"
---

# VCR cassettes

- Cassettes are recorded HTTP interactions for acceptance tests. Tests replay them, they are not sent to a server.
- The save hook in `cloudamqp/provider_test.go` sanitizes each interaction before it is written. After that, the stored `content_length` and `Content-Length` header can differ from the body length. This is expected fixture metadata. go-vcr copies these values into the replayed response, but the provider reads the body to the end and does not depend on them. Do not flag the mismatch.
- Values such as `REDACTED`, `***` in URLs, or an environment variable name (for example `DATADOG_APIKEY`) are placeholders from the sanitizer. They are expected.
- The instances in cassettes are test instances. They are deleted after the recording.
