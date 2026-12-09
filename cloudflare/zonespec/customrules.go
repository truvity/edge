package zonespec

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"
)

// Custom firewall rules and custom responses.
//
// A custom rule is a rule of the zone's http_request_firewall_custom entry
// point ruleset: an expression and an action. The same phase carries the
// trusted clients' skip rule; the two blocks are assembled into one ordered
// list (the skip rule first), so declaring both is not a conflict. A zone has
// ONE entry point ruleset per phase, so a rule created beside these in the
// dashboard is replaced on the next apply.
const (
	// Longest name, as for a rate limiting rule.
	maxRuleNameLength = 200

	// maxResponseContent is the body size this library accepts for a custom
	// response. Cloudflare publishes 2 KB as the limit of a custom response
	// in a rule's action; a longer body is refused here rather than by the
	// API in the middle of an apply.
	maxResponseContent = 2048

	// Status codes Cloudflare takes for a custom response: 4xx.
	minResponseStatus = 400
	maxResponseStatus = 499
)

// validResponseContentTypes are the content types Cloudflare takes for a
// custom response.
var validResponseContentTypes = []string{"application/json", "text/html", "text/plain", "text/xml"}

// validCustomRuleActions are the actions of a custom rule this library
// writes. log is Enterprise-only; skip belongs to the trusted clients block
// (its own, narrower, vocabulary); execute is the managed rules' (ManagedWAF).
var validCustomRuleActions = []string{actionBlock, actionManagedChallenge, actionJSChallenge, actionChallenge}

type (
	// Response is a custom response: what a rule with action block answers
	// instead of Cloudflare's block page.
	Response struct {
		// StatusCode is the HTTP status, 400 to 499.
		StatusCode int `json:"statusCode" yaml:"statusCode"`
		// ContentType is application/json, text/html, text/plain or
		// text/xml.
		ContentType string `json:"contentType" yaml:"contentType"`
		// Content is the body, 1 to 2048 bytes of valid UTF-8; for
		// application/json it must be valid JSON.
		Content string `json:"content" yaml:"content"`
	}

	// CustomRules is the zone's custom firewall rules, in evaluation order.
	// A non-nil block owns the http_request_firewall_custom phase (beside the
	// trusted clients' skip rule, which comes first): a rule added in the
	// dashboard is replaced, not merged. A non-nil block with no rules is a
	// policy, not an omission: the phase holds no custom rule.
	CustomRules struct {
		Rules []CustomRule `json:"rules" yaml:"rules"`
	}

	// CustomRule is one custom firewall rule: when the request matches
	// Expression, take Action.
	CustomRule struct {
		// Name of the rule, shown in the dashboard and in security events.
		// Unique within the block; its lower-case letters and digits make
		// the rule's ref ("custom-<name>").
		Name string `json:"name" yaml:"name"`
		// Expression is a Cloudflare expression, passed through; only its
		// length is checked. Required: a rule that matches everything is a
		// mistake, write `true` if it is not.
		Expression string `json:"expression" yaml:"expression"`
		// Action: block, managed_challenge, js_challenge or challenge.
		Action string `json:"action" yaml:"action"`
		// Response answers a block with a response of the rule's own (a
		// status, a content type and a body). Only with action block; nil is
		// Cloudflare's block page (403).
		Response *Response `json:"response,omitempty" yaml:"response,omitempty"`
		// Disabled keeps the rule in the ruleset but turns it off.
		Disabled bool `json:"disabled,omitempty" yaml:"disabled,omitempty"`
	}
)

// Managed reports whether the block declares rules. Nil manages nothing; a
// non-nil block with no rules is a policy (no custom rule).
func (c *CustomRules) Managed() bool { return c != nil }

// validate reports the first problem with a custom response.
func (r *Response) validate(at string) error {
	switch {
	case r.StatusCode < minResponseStatus || r.StatusCode > maxResponseStatus:
		return fmt.Errorf("%s: response statusCode %d must be a 4xx status (%d to %d)", at, r.StatusCode, minResponseStatus, maxResponseStatus)
	case !oneOf(r.ContentType, validResponseContentTypes):
		return fmt.Errorf("%s: response contentType %q must be one of %v", at, r.ContentType, validResponseContentTypes)
	case r.Content == "":
		return fmt.Errorf("%s: response content is required (a body of 1 to %d bytes)", at, maxResponseContent)
	case len(r.Content) > maxResponseContent:
		return fmt.Errorf("%s: response content is %d bytes, Cloudflare takes at most %d", at, len(r.Content), maxResponseContent)
	case !utf8.ValidString(r.Content):
		return fmt.Errorf("%s: response content is not valid UTF-8", at)
	case r.ContentType == "application/json" && !json.Valid([]byte(r.Content)):
		return fmt.Errorf("%s: response content is not valid JSON, and its contentType is application/json", at)
	}

	return nil
}

// validateRuleName holds a rule name to what both kinds of rule share.
func validateRuleName(at, name string) error {
	if name == "" || strings.TrimSpace(name) != name || len(name) > maxRuleNameLength {
		return fmt.Errorf("%s: name is required, without surrounding spaces, at most %d characters", at, maxRuleNameLength)
	}

	return nil
}

// validate reports the first problem with the custom rules.
func (c *CustomRules) validate(zoneID string) error {
	names := map[string]struct{}{}

	for i := range c.Rules {
		rule := &c.Rules[i]
		at := fmt.Sprintf("zone %q: customRules.rules[%d]", zoneID, i)

		if err := validateRuleName(at, rule.Name); err != nil {
			return err
		}

		at += " (" + rule.Name + ")"

		if _, dup := names[rule.Name]; dup {
			return fmt.Errorf("%s: name is used twice", at)
		}

		names[rule.Name] = struct{}{}

		switch {
		case rule.Expression == "":
			return fmt.Errorf("%s: expression is required: a rule that matches everything is a mistake (write true if it is not)", at)
		case len(rule.Expression) > maxExpressionLength:
			return fmt.Errorf("%s: expression is longer than Cloudflare's %d characters", at, maxExpressionLength)
		case rule.Action == actionLog:
			return fmt.Errorf("%s: action %q is Enterprise-only; use one of %v", at, rule.Action, validCustomRuleActions)
		case !oneOf(rule.Action, validCustomRuleActions):
			return fmt.Errorf("%s: action %q must be one of %v", at, rule.Action, validCustomRuleActions)
		case rule.Response != nil && rule.Action != actionBlock:
			return fmt.Errorf("%s: a response goes with action block, not %s", at, rule.Action)
		}

		if rule.Response != nil {
			if err := rule.Response.validate(at); err != nil {
				return err
			}
		}
	}

	return nil
}
