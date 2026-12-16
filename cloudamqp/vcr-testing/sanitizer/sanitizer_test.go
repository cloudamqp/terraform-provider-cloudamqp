package sanitizer

import "testing"

func TestAPIKey(t *testing.T) {
	tests := []struct {
		name string
		body string
		want string
	}{
		{
			name: "top-level field",
			body: `{"id":1,"apikey":"8f4c1e2a-0b3d-4c5e-9f6a-7b8c9d0e1f2a","ready":true}`,
			want: `{"id":1,"apikey":"REDACTED","ready":true}`,
		},
		{
			name: "nested object",
			body: `{"instance":{"apikey":"8f4c1e2a-0b3d-4c5e-9f6a-7b8c9d0e1f2a"}}`,
			want: `{"instance":{"apikey":"REDACTED"}}`,
		},
		{
			name: "list response",
			body: `[{"id":1,"apikey":"key-one"},{"id":2,"apikey":"key-two"}]`,
			want: `[{"id":1,"apikey":"REDACTED"},{"id":2,"apikey":"REDACTED"}]`,
		},
		{
			name: "whitespace around colon",
			body: "{\n  \"apikey\" : \"key-one\"\n}",
			want: "{\n  \"apikey\" : \"REDACTED\"\n}",
		},
		{
			name: "escaped quote in value",
			body: `{"apikey":"a\"b","name":"x"}`,
			want: `{"apikey":"REDACTED","name":"x"}`,
		},
		{
			name: "similar field names are kept",
			body: `{"api_key":"keep","apikey_id":"keep","name":"apikey"}`,
			want: `{"api_key":"keep","apikey_id":"keep","name":"apikey"}`,
		},
		{
			name: "no apikey",
			body: `{"id":1}`,
			want: `{"id":1}`,
		},
		{
			name: "empty body",
			body: ``,
			want: ``,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := APIKey(tt.body); got != tt.want {
				t.Errorf("APIKey() = %s, want %s", got, tt.want)
			}
		})
	}
}
