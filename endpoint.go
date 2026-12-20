package main

import (
	"fmt"
	"net/url"
	"strings"
)

const urlExample = "http://127.0.0.1:8080/v1/chat/completions"

// endpointURL returns HEY_URL after checking it is a full http(s) URL. There
// is no default: every setup's endpoint is different. The error says what is
// wrong and what a valid value looks like.
func endpointURL(getenv func(string) string) (string, error) {
	raw := strings.TrimSpace(getenv("HEY_URL"))
	if raw == "" {
		return "", fmt.Errorf("HEY_URL is not set; set it to your chat/completions endpoint, e.g. %s", urlExample)
	}
	u, err := url.Parse(raw)
	switch {
	case err != nil:
		return "", fmt.Errorf("HEY_URL %q is not a valid URL (%v); it should look like %s", raw, err, urlExample)
	case u.Scheme == "" || u.Host == "":
		// "arbiter.localhost" or "localhost:8080" parse as a path or scheme.
		return "", fmt.Errorf("HEY_URL %q is missing http:// or https://; it should be the full endpoint URL, e.g. http://%s/v1/chat/completions",
			raw, strings.TrimSuffix(strings.TrimPrefix(raw, "//"), "/"))
	case u.Scheme != "http" && u.Scheme != "https":
		return "", fmt.Errorf("HEY_URL %q must start with http:// or https://, not %s://", raw, u.Scheme)
	case u.User != nil:
		return "", fmt.Errorf("HEY_URL must not contain credentials; use HEY_API_KEY_FILE for a token")
	case u.Path == "" || u.Path == "/":
		return "", fmt.Errorf("HEY_URL %q has no path; it should be the chat/completions endpoint, e.g. %s/v1/chat/completions",
			raw, strings.TrimSuffix(raw, "/"))
	}
	return raw, nil
}
