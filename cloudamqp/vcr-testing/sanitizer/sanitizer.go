package sanitizer

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

func FilterSensitiveData(jsonBody, value, placeholder string) string {
	if len(value) == 0 {
		return jsonBody
	}
	return strings.ReplaceAll(jsonBody, value, placeholder)
}

// Matches every "apikey" field at any depth, so nested and list responses are covered.
var apiKeyPattern = regexp.MustCompile(`"apikey"(\s*):(\s*)"(?:[^"\\]|\\.)*"`)

func APIKey(jsonBody string) string {
	return apiKeyPattern.ReplaceAllString(jsonBody, `"apikey"$1:$2"REDACTED"`)
}

func URL(jsonBody string) string {
	urlFields := []string{"url", "urls.external", "urls.internal"}
	for _, urlField := range urlFields {
		field := gjson.Get(jsonBody, urlField)
		if field.Exists() {
			u, _ := url.Parse(field.String())
			sanitizedUrl := fmt.Sprintf("%s://%s:***@%s%s", u.Scheme, u.User.Username(), u.Host, u.Path)
			jsonBody, _ = sjson.Set(jsonBody, urlField, sanitizedUrl)
		}
	}
	return jsonBody
}
