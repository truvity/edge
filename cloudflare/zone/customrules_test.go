package zone

import (
	"testing"

	"github.com/pulumi/pulumi/sdk/v3/go/common/resource"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const customRulesName = rulesetType + "/firewall-custom-example"

const tooManyBody = `{"message":"Too many requests. Please try again later.","code":"429"}`

func blockInternal() CustomRule {
	return CustomRule{
		Name:       "block-internal",
		Expression: `http.host in {"app.example.com"} and starts_with(lower(http.request.uri.path), "/internal/")`,
		Action:     "block",
	}
}

func firewallRulesOf(t *testing.T, m *mocks) []resource.PropertyMap {
	t.Helper()

	set, ok := m.res[customRulesName]
	require.True(t, ok, "the custom firewall ruleset was not registered")

	var out []resource.PropertyMap
	for _, rule := range set["rules"].ArrayValue() {
		out = append(out, rule.ObjectValue())
	}

	return out
}

func TestCustomRulesAreTheFirewallPhase(t *testing.T) {
	m := run(t, Args{ZoneID: "zone-1", CustomRules: &CustomRules{Rules: []CustomRule{blockInternal()}}})

	set := m.res[customRulesName]
	assert.Equal(t, "http_request_firewall_custom", set["phase"].StringValue())
	assert.Equal(t, "zone", set["kind"].StringValue())

	got := firewallRulesOf(t, m)
	require.Len(t, got, 1)
	assert.Equal(t, "block", got[0]["action"].StringValue())
	assert.Equal(t, "block-internal", got[0]["description"].StringValue())
	assert.Equal(t, "custom-block-internal", got[0]["ref"].StringValue())
	assert.True(t, got[0]["enabled"].BoolValue())
	assert.Contains(t, got[0]["expression"].StringValue(), `starts_with(lower(http.request.uri.path), "/internal/")`)
	assert.False(t, got[0].HasValue("actionParameters"), "no response: Cloudflare's block page")
}

func TestCustomRuleResponse(t *testing.T) {
	r := blockInternal()
	r.Response = &Response{StatusCode: 403, ContentType: "application/json", Content: `{"message":"Forbidden"}`}

	got := firewallRulesOf(t, run(t, Args{ZoneID: "zone-1", CustomRules: &CustomRules{Rules: []CustomRule{r}}}))
	require.Len(t, got, 1)

	resp := got[0]["actionParameters"].ObjectValue()["response"].ObjectValue()
	assert.EqualValues(t, 403, resp["statusCode"].NumberValue())
	assert.Equal(t, "application/json", resp["contentType"].StringValue())
	assert.Equal(t, `{"message":"Forbidden"}`, resp["content"].StringValue())
}

func TestCustomRulesComeAfterTheTrustedClientsSkip(t *testing.T) {
	m := run(t, Args{
		ZoneID:         "zone-1",
		TrustedClients: validTrusted(),
		CustomRules:    &CustomRules{Rules: []CustomRule{blockInternal()}},
	})

	got := firewallRulesOf(t, m)
	require.Len(t, got, 2)
	assert.Equal(t, "skip", got[0]["action"].StringValue(), "a trusted client is let through before a custom rule can block it")
	assert.Equal(t, "block", got[1]["action"].StringValue())
}

func TestCustomRulesLeaveThePhaseAloneWhenNil(t *testing.T) {
	m := run(t, Args{ZoneID: "zone-1", SSL: "full"})
	assert.NotContains(t, m.res, customRulesName)
}

func TestEmptyCustomRulesApplyAnEmptyRuleset(t *testing.T) {
	m := run(t, Args{ZoneID: "zone-1", CustomRules: &CustomRules{}})
	assert.Empty(t, firewallRulesOf(t, m), "a declared block with no rules clears the phase")
}

func TestRateLimitResponse(t *testing.T) {
	r := ingestRule()
	r.Response = &Response{StatusCode: 429, ContentType: "application/json", Content: tooManyBody}

	got := rateLimitRulesOf(t, run(t, Args{ZoneID: "zone-1", RateLimits: proLimits(r)}))
	require.Len(t, got, 1)

	resp := got[0]["actionParameters"].ObjectValue()["response"].ObjectValue()
	assert.EqualValues(t, 429, resp["statusCode"].NumberValue())
	assert.Equal(t, "application/json", resp["contentType"].StringValue())
	assert.Equal(t, tooManyBody, resp["content"].StringValue())
	assert.True(t, got[0]["ratelimit"].IsObject(), "the rate limit block is kept beside the response")
}

func TestRateLimitWithoutResponseHasNoActionParameters(t *testing.T) {
	got := rateLimitRulesOf(t, run(t, Args{ZoneID: "zone-1", RateLimits: proLimits(ingestRule())}))
	require.Len(t, got, 1)
	assert.False(t, got[0].HasValue("actionParameters"))
}
