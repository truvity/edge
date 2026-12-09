package zonespec

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func okRule() CustomRule {
	return CustomRule{Name: "block-internal", Expression: `starts_with(http.request.uri.path, "/internal/")`, Action: "block"}
}

func okResponse() *Response {
	return &Response{StatusCode: 429, ContentType: "application/json", Content: `{"code":"429"}`}
}

func customArgs(rules ...CustomRule) *Args {
	return &Args{ZoneID: "z", CustomRules: &CustomRules{Rules: rules}}
}

func TestCustomRulesAccepted(t *testing.T) {
	r := okRule()
	r.Response = okResponse()
	r2 := CustomRule{Name: "challenge-admin", Expression: "true", Action: "managed_challenge"}

	require.NoError(t, customArgs(r, r2).Validate())

	// A block with no rules is a policy, and counts as managing the phase.
	require.NoError(t, (&Args{ZoneID: "z", CustomRules: &CustomRules{}}).Validate())
}

func TestCustomRulesRefused(t *testing.T) {
	withResponse := func(mutate func(*Response)) CustomRule {
		r := okRule()
		r.Response = okResponse()
		mutate(r.Response)

		return r
	}

	for name, tc := range map[string]struct {
		rules []CustomRule
		want  string
	}{
		"no name":         {[]CustomRule{{Expression: "true", Action: "block"}}, "name is required"},
		"padded name":     {[]CustomRule{{Name: " a", Expression: "true", Action: "block"}}, "name is required"},
		"no expression":   {[]CustomRule{{Name: "a", Action: "block"}}, "expression is required"},
		"long expression": {[]CustomRule{{Name: "a", Expression: strings.Repeat("x", 4097), Action: "block"}}, "longer than Cloudflare's 4096"},
		"log":             {[]CustomRule{{Name: "a", Expression: "true", Action: "log"}}, "Enterprise-only"},
		"skip":            {[]CustomRule{{Name: "a", Expression: "true", Action: "skip"}}, `action "skip" must be one of`},
		"no action":       {[]CustomRule{{Name: "a", Expression: "true"}}, "must be one of"},
		"duplicate name":  {[]CustomRule{okRule(), okRule()}, "name is used twice"},
		"response on a challenge": {[]CustomRule{{
			Name: "a", Expression: "true", Action: "js_challenge", Response: okResponse(),
		}}, "a response goes with action block, not js_challenge"},
		"status below 4xx": {[]CustomRule{withResponse(func(r *Response) { r.StatusCode = 200 })}, "must be a 4xx status"},
		"status above 4xx": {[]CustomRule{withResponse(func(r *Response) { r.StatusCode = 503 })}, "must be a 4xx status"},
		"unknown type":     {[]CustomRule{withResponse(func(r *Response) { r.ContentType = "image/png" })}, "contentType"},
		"no content":       {[]CustomRule{withResponse(func(r *Response) { r.Content = "" })}, "content is required"},
		"long content":     {[]CustomRule{withResponse(func(r *Response) { r.ContentType = "text/plain"; r.Content = strings.Repeat("x", 2049) })}, "at most 2048"},
		"invalid utf-8":    {[]CustomRule{withResponse(func(r *Response) { r.ContentType = "text/plain"; r.Content = "\xff" })}, "not valid UTF-8"},
		"json that is not": {[]CustomRule{withResponse(func(r *Response) { r.Content = `{"code":` })}, "not valid JSON"},
	} {
		err := customArgs(tc.rules...).Validate()
		require.Error(t, err, name)
		assert.Contains(t, err.Error(), tc.want, name)
	}
}

func TestRateLimitResponseRules(t *testing.T) {
	rule := RateLimitRule{
		Name: "a", Endpoints: []Endpoint{{Host: "app.example.com", Path: "/x"}},
		Period: 60, Requests: 5, MitigationTimeout: 60, Action: "block", Response: okResponse(),
	}
	limits := func(r RateLimitRule) *Args {
		return &Args{ZoneID: "z", RateLimits: &RateLimits{Plan: PlanPro, Rules: []RateLimitRule{r}}}
	}

	require.NoError(t, limits(rule).Validate())

	bad := rule
	bad.Response = &Response{StatusCode: 429, ContentType: "application/json", Content: "nope"}
	err := limits(bad).Validate()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "not valid JSON")

	challenge := rule
	challenge.Action = "managed_challenge"
	challenge.MitigationTimeout = 0
	err = limits(challenge).Validate()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "a response goes with action block, not managed_challenge")
}
