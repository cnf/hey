package main

import (
	"regexp"
	"strconv"
)

// Redaction replaces secret-looking values in text before it is sent to the
// model. It is pattern-based and deliberately limited to high-confidence
// shapes (credential formats, auth headers, password/secret values, private
// keys, user:password in URLs, token formats) so ordinary output is left
// alone. It is not a guarantee: anything it doesn't recognise is still sent.
// It is on by default (HEY_REDACT=0 turns it off).
const redacted = "[REDACTED]"

type redactor struct {
	re   *regexp.Regexp
	repl string
}

// Order matters: structured forms (keys, headers, flags, URLs) run before the
// loose token-shaped patterns, so the more specific replacement wins.
var redactors = []redactor{
	// PEM private key blocks, possibly several lines.
	{regexp.MustCompile(`(?s)-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----.*?-----END [A-Z0-9 ]*PRIVATE KEY-----`), "[REDACTED PRIVATE KEY]"},
	// user:password@ in a URL, keeping scheme, user and host.
	{regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.-]*://[^/\s:@]+):[^@\s/]+@`), "${1}:" + redacted + "@"},
	// Authorization and Proxy-Authorization headers, also inside curl -H '...'.
	{regexp.MustCompile(`(?i)\b((?:proxy-)?authorization\s*:\s*(?:bearer|basic|token|digest|negotiate)?\s*)[^\s'"]+`), "${1}" + redacted},
	{regexp.MustCompile(`(?i)\b(x-api-key\s*:\s*)[^\s'"]+`), "${1}" + redacted},
	// A bare Bearer token.
	{regexp.MustCompile(`(?i)\b(bearer\s+)[A-Za-z0-9._~+/-]{16,}=*`), "${1}" + redacted},
	// password=..., "secret": "...", GITHUB_TOKEN=..., in env dumps, config and
	// JSON. The key has to end in a secret-ish word, so max_tokens= or PWD= are
	// left alone.
	{regexp.MustCompile(`(?i)\b("?[A-Za-z0-9_.-]*(?:password|passwd|secret|token|api[_-]?key|apikey|access[_-]?key|private[_-]?key|credential|credentials|passphrase)"?\s*[:=]\s*)("[^"]*"|'[^']*'|[^\s,;}\]]+)`), "${1}" + redacted},
	// --password VALUE and --password=VALUE style flags.
	{regexp.MustCompile(`(?i)(--?(?:password|passwd|token|secret|api-key|apikey|client-secret|access-token)[= ]\s*)("[^"]*"|'[^']*'|[^\s'"]+)`), "${1}" + redacted},
	// Well-known token formats.
	{regexp.MustCompile(`\b(?:AKIA|ASIA)[0-9A-Z]{16}\b`), redacted},                                     // AWS access key id
	{regexp.MustCompile(`\bgh[pousr]_[A-Za-z0-9]{20,}\b`), redacted},                                    // GitHub
	{regexp.MustCompile(`\bgithub_pat_[A-Za-z0-9_]{20,}\b`), redacted},                                  // GitHub fine-grained
	{regexp.MustCompile(`\bsk-(?:ant-|proj-)?[A-Za-z0-9_-]{20,}\b`), redacted},                          // OpenAI, Anthropic
	{regexp.MustCompile(`\bsk_(?:live|test)_[A-Za-z0-9]{16,}\b`), redacted},                             // Stripe
	{regexp.MustCompile(`\bAIza[0-9A-Za-z_-]{35}\b`), redacted},                                         // Google API key
	{regexp.MustCompile(`\bglpat-[A-Za-z0-9_-]{20,}\b`), redacted},                                      // GitLab
	{regexp.MustCompile(`\bxox[abprs]-[A-Za-z0-9-]{10,}\b`), redacted},                                  // Slack
	{regexp.MustCompile(`\bnpm_[A-Za-z0-9]{36}\b`), redacted},                                           // npm
	{regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\b`), redacted}, // JWT
}

// redact returns s with secret-looking values replaced, and the number of
// values replaced.
func redact(s string) (string, int) {
	n := 0
	for _, r := range redactors {
		c := len(r.re.FindAllStringIndex(s, -1))
		if c == 0 {
			continue
		}
		n += c
		s = r.re.ReplaceAllString(s, r.repl)
	}
	return s, n
}

// redactNote describes redactions for the dim status line; "" when none.
func redactNote(n int) string {
	if n == 0 {
		return ""
	}
	if n == 1 {
		return "redacted 1 secret-looking value before sending"
	}
	return "redacted " + strconv.Itoa(n) + " secret-looking values before sending"
}
