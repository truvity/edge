package catalog_test

import (
	"reflect"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/truvity/edge/v4/catalog"
)

const fixture = `
version: 1
exposures:
  public:
    class: edge
    arrival: cloudflare-tunnel
    project_groups:
      overrides:
        dev:
          shop:
            group: shop-primary
            description: The shop.
            names:
              shop.dev.example.com: {listener_name: shop, secret_name: shop-tls}
    clusters:
      dev:
        groups:
          shop:
            domains: ["*.shop.dev.example.com"]
            route_namespaces: [shop]
            listener_set: true
          console:
            domains: [console.dev.example.com]
            route_namespaces: [console]
            listener_set: true
      prod:
        groups:
          console:
            domains: [console.prod.example.com]
            route_namespaces: [console]
            listener_set: true
`

var projects = []catalog.Project{
	{Name: "shop", Endpoints: []catalog.Endpoint{
		{Environment: "dev", Hostname: "shop.dev.example.com"},
		{Environment: "prod", Hostname: "shop.prod.example.com"},
	}},
	{Name: "api", Endpoints: []catalog.Endpoint{
		{Environment: "dev", Hostname: "api.dev.example.com"},
		{Environment: "dev", Hostname: "ssi.dev.example.com"},
	}},
	{Name: "idle"},
}

func load(t *testing.T, doc string) *catalog.Config {
	t.Helper()

	c, err := catalog.Load(fstest.MapFS{catalog.FileName: {Data: []byte(doc)}})
	if err != nil {
		t.Fatal(err)
	}

	return c
}

func TestWithProjectsGeneratesOneGroupPerProjectPerCluster(t *testing.T) {
	c := load(t, fixture)
	if err := c.WithProjects(projects); err != nil {
		t.Fatal(err)
	}

	var names []string
	for _, g := range c.Groups("public", "dev") {
		names = append(names, g.Name)
	}

	if got, want := strings.Join(names, ","), "api,console,shop,shop-primary"; got != want {
		t.Fatalf("dev groups = %s, want %s", got, want)
	}

	api := c.Groups("public", "dev")[0]
	if got := strings.Join(api.Hosts(), ","); got != "api.dev.example.com,ssi.dev.example.com" {
		t.Errorf("api hosts = %s (endpoint order is the project's)", got)
	}

	if api.ListenerSet != catalog.ListenerSetServe || strings.Join(api.RouteNamespaces, ",") != "api" {
		t.Errorf("api group = %+v, want served, admitting its own namespace", api)
	}

	var primary catalog.NamedGroup

	for _, g := range c.Groups("public", "dev") {
		if g.Name == "shop-primary" {
			primary = g
		}
	}

	if primary.Description != "The shop." || primary.Domains[0].ListenerNameOrDefault() != "shop" ||
		primary.Domains[0].SecretNameOrDefault() != "shop-tls" {
		t.Errorf("override not applied: %+v", primary)
	}

	// A project with no endpoint on a cluster gets no group there.
	if got := len(c.Groups("public", "prod")); got != 2 {
		t.Errorf("prod has %d groups, want console and shop", got)
	}
}

func TestGeneratedHostsJoinTheTunnelList(t *testing.T) {
	c := load(t, fixture)
	if err := c.WithProjects(projects); err != nil {
		t.Fatal(err)
	}

	hosts := strings.Join(c.TunnelHosts("dev"), ",")
	for _, want := range []string{"api.dev.example.com", "ssi.dev.example.com", "shop.dev.example.com"} {
		if !strings.Contains(hosts, want) {
			t.Errorf("tunnel hosts %s lack %s", hosts, want)
		}
	}
}

func TestWithProjectsRefusals(t *testing.T) {
	for name, tc := range map[string]struct {
		doc      string
		projects []catalog.Project
		want     string
	}{
		"a generated name meets a written one": {
			doc:  strings.Replace(fixture, "group: shop-primary", "group: console", 1),
			want: "a group of that name is written",
		},
		"an override for a project that left": {
			doc:      fixture,
			projects: projects[1:],
			want:     "no endpoint on this cluster",
		},
		"two groups on one host": {
			doc: fixture,
			projects: append([]catalog.Project{{Name: "dup", Endpoints: []catalog.Endpoint{
				{Environment: "dev", Hostname: "console.dev.example.com"},
			}}}, projects...),
			want: "claimed on dev",
		},
	} {
		t.Run(name, func(t *testing.T) {
			ps := tc.projects
			if ps == nil {
				ps = projects
			}

			err := load(t, tc.doc).WithProjects(ps)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want it to contain %q", err, tc.want)
			}
		})
	}
}

func TestWithProjectsAdmitsTheProjectsRouteNamespace(t *testing.T) {
	ps := []catalog.Project{
		{Name: "shop", Endpoints: []catalog.Endpoint{{Environment: "dev", Hostname: "shop.dev.example.com"}}},
		{Name: "api", Namespace: "v-api-c", ParentRefsSince: "2.0.0", Endpoints: []catalog.Endpoint{{Environment: "dev", Hostname: "api.dev.example.com"}}},
	}

	c := load(t, fixture)
	if err := c.WithProjects(ps); err != nil {
		t.Fatal(err)
	}

	// The group keeps the project's name; what it admits is the namespace.
	var api, shop catalog.NamedGroup

	for _, g := range c.Groups("public", "dev") {
		switch g.Name {
		case "api":
			api = g
		case "shop-primary":
			shop = g
		}
	}

	if got := strings.Join(api.RouteNamespaces, ","); got != "v-api-c" {
		t.Errorf("api route namespaces = %q, want v-api-c", got)
	}

	if got := strings.Join(shop.RouteNamespaces, ","); got != "shop" {
		t.Errorf("shop route namespaces = %q, want its own name", got)
	}

	// The ListenerSet lookup stays keyed by the project's name.
	in := groupsInput()
	in.Projects = ps
	in.PlatformConsumers = map[string]string{"console": "console"}

	got, err := c.DeriveGroups(in)
	if err != nil {
		t.Fatal(err)
	}

	refs, err := got.ListenerSetsFor([]catalog.ProjectHost{{Project: "api", Hostname: "api.dev.example.com"}}, ps)
	if err != nil {
		t.Fatal(err)
	}

	if refs["api"] != (catalog.ListenerSetRef{Name: "api", Namespace: "gw-system", ParentRefsSince: "2.0.0"}) {
		t.Fatalf("refs: %+v", refs)
	}

	if _, ok := refs["v-api-c"]; ok {
		t.Fatalf("refs are keyed by project name: %+v", refs)
	}
}

// Components of one installation share a namespace, so projects sharing one
// is valid input, not a clash.
func TestWithProjectsAcceptsProjectsSharingANamespace(t *testing.T) {
	ps := []catalog.Project{
		{Name: "a", Namespace: "shared-ns", Endpoints: []catalog.Endpoint{{Environment: "dev", Hostname: "a.dev.example.com"}}},
		{Name: "b", Namespace: "shared-ns", Endpoints: []catalog.Endpoint{{Environment: "dev", Hostname: "b.dev.example.com"}}},
	}

	c := load(t, `
version: 1
exposures:
  public:
    class: edge
    arrival: cloudflare-tunnel
    project_groups: {}
    clusters:
      dev: {}
`)
	if err := c.WithProjects(ps); err != nil {
		t.Fatal(err)
	}

	for _, g := range c.Groups("public", "dev") {
		if g.Name != "a" && g.Name != "b" {
			continue
		}

		if got := strings.Join(g.RouteNamespaces, ","); got != "shared-ns" {
			t.Errorf("group %s route namespaces = %q, want shared-ns", g.Name, got)
		}
	}

	// A group on the shared namespace is business.
	in := groupsInput()
	in.Projects = append(in.Projects, ps...)

	cat := groupsCatalog()
	cat.Exposures["public"].Clusters["dev"].Groups["both"] = catalog.Group{
		ListenerSet: catalog.ListenerSetServe, Domains: []catalog.Domain{{Host: "both.dev.example.com"}}, RouteNamespaces: []string{"shared-ns"},
	}

	got, err := cat.DeriveGroups(in)
	if err != nil {
		t.Fatal(err)
	}

	if !reflect.DeepEqual(group(t, got, "both").AllowedRoutes, catalog.NamespacesGrant([]string{"shared-ns"}, catalog.RouteKinds())) {
		t.Fatalf("both: %+v", group(t, got, "both").AllowedRoutes)
	}
}

func TestOverrideOnAnExposureThatLacksTheCluster(t *testing.T) {
	doc := strings.Replace(fixture, "        dev:\n          shop:", "        nowhere:\n          shop:", 1)

	err := load(t, doc).WithProjects(projects)
	if err == nil || !strings.Contains(err.Error(), "does not run on that cluster") {
		t.Fatalf("err = %v", err)
	}
}

func TestACatalogWithoutGenerationIsValidatedByLoad(t *testing.T) {
	_, err := catalog.Load(fstest.MapFS{catalog.FileName: {Data: []byte(`
version: 1
exposures:
  public:
    class: edge
    arrival: cloudflare-tunnel
    clusters:
      dev:
        groups: {}
`)}})
	if err == nil || !strings.Contains(err.Error(), "admits no listener") {
		t.Fatalf("err = %v", err)
	}
}

func TestUnknownKeysAreRefused(t *testing.T) {
	_, err := catalog.Load(fstest.MapFS{catalog.FileName: {Data: []byte("version: 1\nbogus: 1\nexposures: {}\n")}})
	if err == nil {
		t.Fatal("an unknown key loaded")
	}
}

func TestGrants(t *testing.T) {
	kinds := []catalog.RouteKind{{Group: "gateway.networking.k8s.io", Kind: "HTTPRoute"}}

	one := catalog.NamespacesGrant([]string{"a"}, kinds)
	if one.AllowedNamespaces.Selector.MatchLabels[catalog.NamespaceNameLabel] != "a" || len(one.AllowedNamespaces.Selector.MatchExpressions) != 0 {
		t.Errorf("one namespace is a plain match: %+v", one)
	}

	many := catalog.NamespacesGrant([]string{"b", "a"}, kinds)
	expr := many.AllowedNamespaces.Selector.MatchExpressions
	if len(expr) != 1 || expr[0].Operator != "In" || strings.Join(expr[0].Values, ",") != "a,b" {
		t.Errorf("several namespaces are one sorted In expression: %+v", many)
	}

	if many.AllowedNamespaces.From != catalog.FromSelector {
		t.Errorf("from = %s", many.AllowedNamespaces.From)
	}
}

const dnsElsewhereDoc = `
version: 1
exposures:
  public:
    class: edge
    arrival: cloudflare-tunnel
    cloudflare_accounts: [main]
    clusters:
      dev:
        groups:
          legacy:
            domains:
              - host: old.dev.example.com
                dns_elsewhere: true
              - new.dev.example.com
            route_namespaces: [legacy]
`

func TestDNSElsewhereIsReadOnATunnelDomain(t *testing.T) {
	c := load(t, dnsElsewhereDoc)

	g := c.Groups("public", "dev")[0]
	if !g.Domains[0].DNSElsewhere || g.Domains[1].DNSElsewhere {
		t.Fatalf("dns_elsewhere = %v, %v, want true then false", g.Domains[0].DNSElsewhere, g.Domains[1].DNSElsewhere)
	}

	if got := strings.Join(g.Hosts(), ","); got != "old.dev.example.com,new.dev.example.com" {
		t.Errorf("hosts = %s: the name keeps its place in the group", got)
	}
}

func TestDNSElsewhereIsRefusedOffATunnel(t *testing.T) {
	for _, arrival := range []string{catalog.ArrivalPrivateClusterIP, catalog.ArrivalNLB} {
		doc := strings.Replace(dnsElsewhereDoc, "arrival: cloudflare-tunnel\n    cloudflare_accounts: [main]", "arrival: "+arrival, 1)

		_, err := catalog.Load(fstest.MapFS{catalog.FileName: {Data: []byte(doc)}})
		if err == nil || !strings.Contains(err.Error(), "dns_elsewhere") || !strings.Contains(err.Error(), "old.dev.example.com") {
			t.Errorf("arrival %s: err = %v, want dns_elsewhere refused", arrival, err)
		}
	}
}

func TestDomainMappingStillRefusesUnknownKeys(t *testing.T) {
	doc := strings.Replace(dnsElsewhereDoc, "dns_elsewhere: true", "dns_elsewhere: true\n                dns_else: true", 1)

	_, err := catalog.Load(fstest.MapFS{catalog.FileName: {Data: []byte(doc)}})
	if err == nil || !strings.Contains(err.Error(), "dns_else") {
		t.Errorf("err = %v, want the unknown key named", err)
	}
}

const wafDoc = `
version: 1
exposures:
  public:
    class: edge
    arrival: cloudflare-tunnel
    cloudflare_accounts: [main]
    clusters:
      dev:
        groups:
          apps:
            domains:
              - app.dev.example.com
              - {host: status.dev.example.com, waf: off, waf_reason: served by a third party}
            route_namespaces: [apps]
`

func TestWAFOptOutIsReadWithItsReason(t *testing.T) {
	g := load(t, wafDoc).Groups("public", "dev")[0]

	if !g.Domains[0].WAFCovered() || g.Domains[1].WAFCovered() {
		t.Fatalf("covered = %v, %v, want true then false: absent is on", g.Domains[0].WAFCovered(), g.Domains[1].WAFCovered())
	}

	if g.Domains[1].WAFReason != "served by a third party" {
		t.Errorf("reason = %q", g.Domains[1].WAFReason)
	}
}

func TestWAFRefusals(t *testing.T) {
	for name, tc := range map[string]struct{ old, new, want string }{
		"off needs a reason":  {", waf_reason: served by a third party", "", "waf_reason: required"},
		"reason needs off":    {"app.dev.example.com\n", "{host: app.dev.example.com, waf_reason: why}\n", "only meaningful with waf: off"},
		"only off is a value": {"waf: off", "waf: on", `"on" is not "off"`},
		"unknown key refused": {"waf: off", "waf: off, wafe: 1", "wafe"},
		"off off a tunnel": {
			"arrival: cloudflare-tunnel\n    cloudflare_accounts: [main]", "arrival: " + catalog.ArrivalPrivateClusterIP,
			"only a cloudflare-tunnel exposure",
		},
	} {
		t.Run(name, func(t *testing.T) {
			doc := strings.Replace(wafDoc, tc.old, tc.new, 1)
			if doc == wafDoc {
				t.Fatalf("fixture has no %q", tc.old)
			}

			_, err := catalog.Load(fstest.MapFS{catalog.FileName: {Data: []byte(doc)}})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestWAFOptOutFlowsFromAProjectEndpoint(t *testing.T) {
	c := load(t, fixture)

	err := c.WithProjects([]catalog.Project{{Name: "shop", Endpoints: []catalog.Endpoint{
		{Environment: "dev", Hostname: "shop.dev.example.com"},
		{Environment: "dev", Hostname: "pay.dev.example.com", WAFOff: "a payment provider posts raw bodies"},
	}}})
	if err != nil {
		t.Fatal(err)
	}

	for _, g := range c.Groups("public", "dev") {
		for _, d := range g.Domains {
			switch d.Host {
			case "shop.dev.example.com":
				if !d.WAFCovered() {
					t.Errorf("%s is opted out; absent is on", d.Host)
				}
			case "pay.dev.example.com":
				if d.WAFCovered() || d.WAFReason == "" {
					t.Errorf("%s: covered=%v reason=%q, want opted out with the reason", d.Host, d.WAFCovered(), d.WAFReason)
				}
			}
		}
	}
}
