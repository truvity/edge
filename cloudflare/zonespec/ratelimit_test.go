package zonespec_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/truvity/edge/v4/cloudflare/zonespec"
)

func rateLimitRule(name string) zonespec.RateLimitRule {
	return zonespec.RateLimitRule{
		Name:              name,
		Expression:        `http.request.uri.path eq "/collect"`,
		Period:            10,
		Requests:          20,
		MitigationTimeout: 10,
		Action:            "block",
	}
}

func TestRateLimitPlanFields(t *testing.T) {
	hostEndpoint := rateLimitRule("ingest")
	hostEndpoint.Expression = ""
	hostEndpoint.Endpoints = []zonespec.Endpoint{{Host: "app.example.com", Path: "/collect"}}

	hostExpression := rateLimitRule("ingest")
	hostExpression.Expression = `http.host eq "app.example.com" and http.request.uri.path eq "/collect"`

	prefixAndBot := rateLimitRule("ingest")
	prefixAndBot.Expression = `starts_with(http.request.uri.path, "/v1/") and not cf.client.bot`

	literalLooksLikeField := rateLimitRule("ingest")
	literalLooksLikeField.Expression = `http.request.uri.path eq "/http.host/ip.src"`

	headerExpression := rateLimitRule("ingest")
	headerExpression.Expression = `http.request.uri.path eq "/collect" and any(http.request.headers.names[*] eq "x")`

	period60 := rateLimitRule("ingest")
	period60.Period = 60

	tests := []struct {
		name    string
		plan    string
		rules   []zonespec.RateLimitRule
		wantErr []string // all must be in the error; empty means valid
	}{
		{name: "free path only", plan: "free", rules: []zonespec.RateLimitRule{rateLimitRule("ingest")}},
		{name: "free path prefix and verified bot", plan: "free", rules: []zonespec.RateLimitRule{prefixAndBot}},
		{name: "free field name inside a string literal", plan: "free", rules: []zonespec.RateLimitRule{literalLooksLikeField}},
		{
			name:    "free host endpoint refused",
			plan:    "free",
			rules:   []zonespec.RateLimitRule{hostEndpoint},
			wantErr: []string{`zone "z"`, "rateLimits.rules[0]", "ingest", "free plan", "http.host", "http.request.uri.path", "cf.client.bot"},
		},
		{
			name:    "free host in expression refused",
			plan:    "free",
			rules:   []zonespec.RateLimitRule{hostExpression},
			wantErr: []string{"ingest", "free plan", "uses http.host", "allows only http.request.uri.path"},
		},
		{
			name:    "free header field refused",
			plan:    "free",
			rules:   []zonespec.RateLimitRule{headerExpression},
			wantErr: []string{"ingest", "free plan", "uses http.request.headers.names", "allows only"},
		},
		{
			name:    "free two rules refused",
			plan:    "free",
			rules:   []zonespec.RateLimitRule{rateLimitRule("one"), rateLimitRule("two")},
			wantErr: []string{"2 rules", "free plan allows 1"},
		},
		{
			name:    "free period 60 refused",
			plan:    "free",
			rules:   []zonespec.RateLimitRule{period60},
			wantErr: []string{"ingest", "period 60", "free plan", "[10] seconds"},
		},
		{name: "pro host endpoint still passes", plan: "pro", rules: []zonespec.RateLimitRule{hostEndpoint}},
		{name: "pro host expression still passes", plan: "pro", rules: []zonespec.RateLimitRule{hostExpression}},
		{name: "pro period 60 still passes", plan: "pro", rules: []zonespec.RateLimitRule{period60}},
		{name: "business header expression still passes", plan: "business", rules: []zonespec.RateLimitRule{headerExpression}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			args := zonespec.Args{ZoneID: "z", SSL: "strict", RateLimits: &zonespec.RateLimits{Plan: tt.plan, Rules: tt.rules}}

			err := args.Validate()
			if len(tt.wantErr) == 0 {
				require.NoError(t, err)

				return
			}

			require.Error(t, err)

			for _, want := range tt.wantErr {
				assert.Contains(t, err.Error(), want)
			}
		})
	}
}
