package provider

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/Pulsenote/terraform-provider-pulsenote/internal/client"
)

// fakeAPI is an in-memory stand-in for the Pulsenote API, close enough to the
// public spec to drive the provider through real Terraform runs: defaults the
// server fills in, fields it never returns, 404s for things that are gone.
type fakeAPI struct {
	t   *testing.T
	srv *httptest.Server

	mu           sync.Mutex
	seq          int
	domains      map[string]*client.Domain
	monitors     map[string]*client.Monitor
	channels     map[string]*client.AlertChannel
	policies     map[string]*client.EscalationPolicy
	pages        map[string]*client.StatusPage
	destinations map[string]*client.Destination
	templates    map[string]*client.Template

	// flaky makes the next N requests answer 503 first, to exercise retries.
	flaky int
	// requests counts requests by "METHOD /path".
	requests map[string]int
}

const fakeAPIKey = "pk_live_unit_test"

func newFakeAPI(t *testing.T) *fakeAPI {
	t.Helper()
	f := &fakeAPI{
		t:            t,
		domains:      map[string]*client.Domain{},
		monitors:     map[string]*client.Monitor{},
		channels:     map[string]*client.AlertChannel{},
		policies:     map[string]*client.EscalationPolicy{},
		pages:        map[string]*client.StatusPage{},
		destinations: map[string]*client.Destination{},
		templates:    map[string]*client.Template{},
		requests:     map[string]int{},
	}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeAPI) providerConfig() string {
	return fmt.Sprintf(`
provider "pulsenote" {
  api_key  = %q
  base_url = %q
}
`, fakeAPIKey, f.srv.URL)
}

func (f *fakeAPI) newID() string {
	f.seq++
	return fmt.Sprintf("00000000-0000-4000-8000-%012d", f.seq)
}

func (f *fakeAPI) count(key string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.requests[key]
}

func ptr[T any](v T) *T { return &v }

type apiErr struct {
	status int
	msg    string
}

func notFound(what string) *apiErr { return &apiErr{404, "No such " + what} }

var idSeg = `([^/]+)`

type route struct {
	method string
	re     *regexp.Regexp
	h      func(f *fakeAPI, m []string, body map[string]any, q url.Values) (int, any, *apiErr)
}

var routes []route

func on(method, pattern string, h func(f *fakeAPI, m []string, body map[string]any, q url.Values) (int, any, *apiErr)) {
	routes = append(routes, route{method, regexp.MustCompile("^" + strings.ReplaceAll(pattern, "{id}", idSeg) + "$"), h})
}

func (f *fakeAPI) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests[r.Method+" "+r.URL.Path]++

	if r.Header.Get("X-API-Key") != fakeAPIKey {
		writeJSON(w, 401, map[string]any{"statusCode": 401, "message": "Invalid API key"})
		return
	}
	if f.flaky > 0 {
		f.flaky--
		writeJSON(w, 503, map[string]any{"statusCode": 503, "message": "try again"})
		return
	}
	var body map[string]any
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&body)
	}
	for _, rt := range routes {
		if rt.method != r.Method {
			continue
		}
		m := rt.re.FindStringSubmatch(r.URL.Path)
		if m == nil {
			continue
		}
		status, out, e := rt.h(f, m, body, r.URL.Query())
		if e != nil {
			writeJSON(w, e.status, map[string]any{"statusCode": e.status, "message": e.msg})
			return
		}
		writeJSON(w, status, out)
		return
	}
	writeJSON(w, 404, map[string]any{"statusCode": 404, "message": "Cannot " + r.Method + " " + r.URL.Path})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if v != nil {
		_ = json.NewEncoder(w).Encode(v)
	}
}

func str(body map[string]any, k string) (string, bool) {
	v, ok := body[k]
	if !ok || v == nil {
		return "", false
	}
	s, ok := v.(string)
	return s, ok
}

func num(body map[string]any, k string) (int64, bool) {
	v, ok := body[k].(float64)
	return int64(v), ok
}

func has(body map[string]any, k string) bool { _, ok := body[k]; return ok }

func list[T any](m map[string]*T) []T {
	out := make([]T, 0, len(m))
	for _, v := range m {
		out = append(out, *v)
	}
	return out
}

func init() {
	// ---------------------------------------------------------------- domains
	on("GET", "/api/v1/domains", func(f *fakeAPI, _ []string, _ map[string]any, _ url.Values) (int, any, *apiErr) {
		return 200, list(f.domains), nil
	})
	on("POST", "/api/v1/domains", func(f *fakeAPI, _ []string, b map[string]any, _ url.Values) (int, any, *apiErr) {
		name, _ := str(b, "domain")
		for _, d := range f.domains {
			if d.Domain == name {
				return 0, nil, &apiErr{409, "Domain already registered"}
			}
		}
		from := "noreply@" + name
		if v, ok := str(b, "fromEmail"); ok {
			from = v
		}
		d := &client.Domain{
			ID: f.newID(), Domain: name, Status: "PENDING", FromEmail: &from,
			IsDefault: len(f.domains) == 0, CreatedAt: "2026-12-27T10:00:00.000Z",
		}
		if v, ok := str(b, "fromName"); ok {
			d.FromName = &v
		}
		if v, ok := str(b, "region"); ok {
			d.Region = &v
		}
		f.domains[d.ID] = d
		return 201, d, nil
	})
	on("PATCH", "/api/v1/domains/{id}", func(f *fakeAPI, m []string, b map[string]any, _ url.Values) (int, any, *apiErr) {
		d, ok := f.domains[m[1]]
		if !ok {
			return 0, nil, notFound("domain")
		}
		if v, ok := str(b, "fromEmail"); ok {
			if !strings.HasSuffix(v, "@"+d.Domain) {
				return 0, nil, &apiErr{400, "From address is not on this domain"}
			}
			d.FromEmail = &v
		}
		if v, ok := str(b, "fromName"); ok {
			d.FromName = &v
		}
		if v, ok := b["isDefault"].(bool); ok && v {
			for _, o := range f.domains {
				o.IsDefault = false
			}
			d.IsDefault = true
		}
		return 200, d, nil
	})
	on("DELETE", "/api/v1/domains/{id}", func(f *fakeAPI, m []string, _ map[string]any, _ url.Values) (int, any, *apiErr) {
		if _, ok := f.domains[m[1]]; !ok {
			return 0, nil, notFound("domain")
		}
		delete(f.domains, m[1])
		return 200, map[string]any{"message": "Deleted"}, nil
	})
	on("GET", "/api/v1/domains/{id}/dns-records", func(f *fakeAPI, m []string, _ map[string]any, _ url.Values) (int, any, *apiErr) {
		d, ok := f.domains[m[1]]
		if !ok {
			return 0, nil, notFound("domain")
		}
		return 200, client.DomainDNSRecords{
			Domain: d.Domain, Status: d.Status,
			Records: []client.DNSRecord{
				{Type: "TXT", Name: "_pulsenote." + d.Domain, Value: "pulsenote-domain-verification=tok-" + d.ID[len(d.ID)-4:], Purpose: "Domain ownership (required)"},
				{Type: "CNAME", Name: "aaa._domainkey." + d.Domain, Value: "aaa.dkim.amazonses.com", Purpose: "DKIM (email signing)"},
				{Type: "CNAME", Name: "bbb._domainkey." + d.Domain, Value: "bbb.dkim.amazonses.com", Purpose: "DKIM (email signing)"},
				{Type: "CNAME", Name: "ccc._domainkey." + d.Domain, Value: "ccc.dkim.amazonses.com", Purpose: "DKIM (email signing)"},
				{Type: "MX", Name: "mail." + d.Domain, Value: "feedback-smtp.eu-west-1.amazonses.com", Purpose: "MAIL FROM (return path)", Priority: ptr(10.0)},
				{Type: "TXT", Name: "mail." + d.Domain, Value: "v=spf1 include:amazonses.com ~all", Purpose: "SPF for MAIL FROM subdomain"},
				{Type: "TXT", Name: "_dmarc." + d.Domain, Value: "v=DMARC1; p=quarantine; rua=mailto:dmarc@" + d.Domain, Purpose: "DMARC policy (recommended)"},
			},
		}, nil
	})

	// --------------------------------------------------------------- monitors
	on("GET", "/api/v1/monitors", func(f *fakeAPI, _ []string, _ map[string]any, _ url.Values) (int, any, *apiErr) {
		return 200, list(f.monitors), nil
	})
	on("POST", "/api/v1/monitors", func(f *fakeAPI, _ []string, b map[string]any, _ url.Values) (int, any, *apiErr) {
		kind, _ := str(b, "type")
		if kind == "" {
			kind = "http"
		}
		mon := &client.Monitor{
			ID: f.newID(), Type: kind, TimeoutMs: 10000, IntervalSeconds: 300, GraceSeconds: 300,
			SSLCheck: true, Status: "pending", Region: "ams3", CreatedAt: "2026-12-27T10:00:00.000Z",
		}
		u, hasURL := str(b, "url")
		switch {
		case kind == "http" && !hasURL:
			return 0, nil, &apiErr{400, "url is required for an HTTP monitor"}
		case kind == "heartbeat" && hasURL:
			return 0, nil, &apiErr{400, "A heartbeat has no URL"}
		}
		if hasURL {
			mon.URL = &u
			parsed, _ := url.Parse(u)
			mon.Name = parsed.Hostname()
		} else {
			mon.Name = "Heartbeat"
			mon.PingURL = ptr("https://api.pulsenote.eu/ping/tok" + mon.ID[len(mon.ID)-4:])
		}
		if e := applyMonitor(mon, b); e != nil {
			return 0, nil, e
		}
		f.monitors[mon.ID] = mon
		return 201, mon, nil
	})
	on("GET", "/api/v1/monitors/{id}", func(f *fakeAPI, m []string, _ map[string]any, _ url.Values) (int, any, *apiErr) {
		mon, ok := f.monitors[m[1]]
		if !ok {
			return 0, nil, notFound("monitor")
		}
		return 200, mon, nil
	})
	on("PATCH", "/api/v1/monitors/{id}", func(f *fakeAPI, m []string, b map[string]any, _ url.Values) (int, any, *apiErr) {
		mon, ok := f.monitors[m[1]]
		if !ok {
			return 0, nil, notFound("monitor")
		}
		if u, ok := str(b, "url"); ok {
			if mon.Type == "heartbeat" {
				return 0, nil, &apiErr{400, "A heartbeat has no URL"}
			}
			mon.URL = &u
		}
		if e := applyMonitor(mon, b); e != nil {
			return 0, nil, e
		}
		return 200, mon, nil
	})
	on("POST", "/api/v1/monitors/{id}/pause", func(f *fakeAPI, m []string, _ map[string]any, _ url.Values) (int, any, *apiErr) {
		mon, ok := f.monitors[m[1]]
		if !ok {
			return 0, nil, notFound("monitor")
		}
		mon.Status, mon.PausedReason = "paused", ptr("user")
		return 201, mon, nil
	})
	on("POST", "/api/v1/monitors/{id}/resume", func(f *fakeAPI, m []string, _ map[string]any, _ url.Values) (int, any, *apiErr) {
		mon, ok := f.monitors[m[1]]
		if !ok {
			return 0, nil, notFound("monitor")
		}
		mon.Status, mon.PausedReason = "pending", nil
		return 201, mon, nil
	})
	on("DELETE", "/api/v1/monitors/{id}", func(f *fakeAPI, m []string, _ map[string]any, _ url.Values) (int, any, *apiErr) {
		if _, ok := f.monitors[m[1]]; !ok {
			return 0, nil, notFound("monitor")
		}
		delete(f.monitors, m[1])
		for _, pg := range f.pages {
			kept := pg.Monitors[:0]
			for _, pm := range pg.Monitors {
				if pm.MonitorID != m[1] {
					kept = append(kept, pm)
				}
			}
			pg.Monitors = kept
		}
		return 200, map[string]any{"message": "Monitor removed"}, nil
	})

	// ---------------------------------------------------------- alert channels
	on("POST", "/api/v1/alert-channels", func(f *fakeAPI, _ []string, b map[string]any, _ url.Values) (int, any, *apiErr) {
		kind, _ := str(b, "type")
		ch := &client.AlertChannel{ID: f.newID(), Type: kind, CreatedAt: "2026-12-27T10:00:00.000Z"}
		switch kind {
		case "slack":
			u, ok := str(b, "webhookUrl")
			if !ok || !strings.HasPrefix(u, "https://hooks.slack.com/services/") {
				return 0, nil, &apiErr{400, "Not a Slack incoming-webhook URL"}
			}
			ch.Name, ch.DisplayHint = "Slack", "hooks.slack.com/…/"+u[len(u)-4:]
		case "email":
			emails, _ := b["emails"].([]any)
			if len(emails) == 0 {
				return 0, nil, &apiErr{400, "emails must contain at least 1 elements"}
			}
			ch.Name = "E-mail"
			ch.DisplayHint = emails[0].(string)
			if len(emails) > 1 {
				ch.DisplayHint += fmt.Sprintf(" +%d", len(emails)-1)
			}
		}
		if v, ok := str(b, "name"); ok {
			ch.Name = v
		}
		f.channels[ch.ID] = ch
		return 201, ch, nil
	})
	on("GET", "/api/v1/alert-channels/{id}", func(f *fakeAPI, m []string, _ map[string]any, _ url.Values) (int, any, *apiErr) {
		ch, ok := f.channels[m[1]]
		if !ok {
			return 0, nil, notFound("alert channel")
		}
		return 200, ch, nil
	})
	on("DELETE", "/api/v1/alert-channels/{id}", func(f *fakeAPI, m []string, _ map[string]any, _ url.Values) (int, any, *apiErr) {
		if _, ok := f.channels[m[1]]; !ok {
			return 0, nil, notFound("alert channel")
		}
		delete(f.channels, m[1])
		return 200, map[string]any{"message": "Alert channel removed"}, nil
	})

	// ------------------------------------------------------ escalation policies
	on("POST", "/api/v1/escalation-policies", func(f *fakeAPI, _ []string, b map[string]any, _ url.Values) (int, any, *apiErr) {
		pol := &client.EscalationPolicy{ID: f.newID(), CreatedAt: "2026-12-27T10:00:00.000Z"}
		if e := f.applyPolicy(pol, b); e != nil {
			return 0, nil, e
		}
		f.policies[pol.ID] = pol
		return 201, pol, nil
	})
	on("GET", "/api/v1/escalation-policies/{id}", func(f *fakeAPI, m []string, _ map[string]any, _ url.Values) (int, any, *apiErr) {
		pol, ok := f.policies[m[1]]
		if !ok {
			return 0, nil, notFound("escalation policy")
		}
		pol.MonitorCount = 0
		for _, mon := range f.monitors {
			if mon.EscalationPolicyID != nil && *mon.EscalationPolicyID == pol.ID {
				pol.MonitorCount++
			}
		}
		return 200, pol, nil
	})
	on("PATCH", "/api/v1/escalation-policies/{id}", func(f *fakeAPI, m []string, b map[string]any, _ url.Values) (int, any, *apiErr) {
		pol, ok := f.policies[m[1]]
		if !ok {
			return 0, nil, notFound("escalation policy")
		}
		if e := f.applyPolicy(pol, b); e != nil {
			return 0, nil, e
		}
		return 200, pol, nil
	})
	on("DELETE", "/api/v1/escalation-policies/{id}", func(f *fakeAPI, m []string, _ map[string]any, _ url.Values) (int, any, *apiErr) {
		if _, ok := f.policies[m[1]]; !ok {
			return 0, nil, notFound("escalation policy")
		}
		delete(f.policies, m[1])
		return 200, map[string]any{"message": "Escalation policy removed"}, nil
	})

	// ------------------------------------------------------------ status pages
	on("POST", "/api/v1/status-pages", func(f *fakeAPI, _ []string, b map[string]any, _ url.Values) (int, any, *apiErr) {
		pg := &client.StatusPage{ID: f.newID(), CreatedAt: "2026-12-27T10:00:00.000Z", Monitors: []client.StatusPageMonitor{}}
		title, _ := str(b, "title")
		pg.Slug = strings.ToLower(strings.ReplaceAll(title, " ", "-"))
		if e := f.applyPage(pg, b); e != nil {
			return 0, nil, e
		}
		f.pages[pg.ID] = pg
		return 201, pg, nil
	})
	on("GET", "/api/v1/status-pages/{id}", func(f *fakeAPI, m []string, _ map[string]any, _ url.Values) (int, any, *apiErr) {
		pg, ok := f.pages[m[1]]
		if !ok {
			return 0, nil, notFound("status page")
		}
		return 200, pg, nil
	})
	on("PATCH", "/api/v1/status-pages/{id}", func(f *fakeAPI, m []string, b map[string]any, _ url.Values) (int, any, *apiErr) {
		pg, ok := f.pages[m[1]]
		if !ok {
			return 0, nil, notFound("status page")
		}
		if e := f.applyPage(pg, b); e != nil {
			return 0, nil, e
		}
		return 200, pg, nil
	})
	on("DELETE", "/api/v1/status-pages/{id}", func(f *fakeAPI, m []string, _ map[string]any, _ url.Values) (int, any, *apiErr) {
		if _, ok := f.pages[m[1]]; !ok {
			return 0, nil, notFound("status page")
		}
		delete(f.pages, m[1])
		return 200, map[string]any{"message": "Status page removed"}, nil
	})

	// ------------------------------------------------------------ destinations
	on("GET", "/api/v1/destinations", func(f *fakeAPI, _ []string, _ map[string]any, _ url.Values) (int, any, *apiErr) {
		out := list(f.destinations)
		for i := range out {
			out[i].SigningSecret = nil
		}
		return 200, out, nil
	})
	on("POST", "/api/v1/destinations", func(f *fakeAPI, _ []string, b map[string]any, _ url.Values) (int, any, *apiErr) {
		kind, _ := str(b, "type")
		name, _ := str(b, "name")
		for _, d := range f.destinations {
			if d.Name == name {
				return 0, nil, &apiErr{409, "A destination with this name exists"}
			}
		}
		d := &client.Destination{ID: f.newID(), Type: kind, Name: name, CreatedAt: "2026-12-27T10:00:00.000Z"}
		if tok, ok := str(b, "token"); ok {
			ch, _ := str(b, "channel")
			_ = tok
			d.DisplayHint = "Acme · #" + strings.TrimPrefix(ch, "#")
		} else if u, ok := str(b, "url"); ok {
			parsed, _ := url.Parse(u)
			d.DisplayHint = parsed.Host + "/…"
		} else {
			return 0, nil, &apiErr{400, "url is required"}
		}
		if kind == "webhook" {
			d.SigningSecret = ptr("whsec_test_" + d.ID[len(d.ID)-4:])
		}
		f.destinations[d.ID] = d
		created := *d
		d.SigningSecret = nil
		return 201, created, nil
	})
	on("DELETE", "/api/v1/destinations/{id}", func(f *fakeAPI, m []string, _ map[string]any, _ url.Values) (int, any, *apiErr) {
		if _, ok := f.destinations[m[1]]; !ok {
			return 0, nil, notFound("destination")
		}
		delete(f.destinations, m[1])
		return 200, nil, nil
	})

	// --------------------------------------------------------------- templates
	on("GET", "/api/v1/templates", func(f *fakeAPI, _ []string, _ map[string]any, q url.Values) (int, any, *apiErr) {
		out := []client.Template{}
		for _, t := range f.templates {
			if loc := q.Get("locale"); loc == "" || t.Locale == loc {
				out = append(out, *t)
			}
		}
		return 200, out, nil
	})
	on("POST", "/api/v1/templates", func(f *fakeAPI, _ []string, b map[string]any, _ url.Values) (int, any, *apiErr) {
		t := &client.Template{ID: f.newID(), IsActive: true, CreatedAt: "2026-12-27T10:00:00.000Z", UpdatedAt: "2026-12-27T10:00:00.000Z"}
		if e := f.applyTemplate(t, b); e != nil {
			return 0, nil, e
		}
		f.templates[t.ID] = t
		return 201, t, nil
	})
	on("GET", "/api/v1/templates/{id}", func(f *fakeAPI, m []string, _ map[string]any, _ url.Values) (int, any, *apiErr) {
		t, ok := f.templates[m[1]]
		if !ok {
			return 0, nil, &apiErr{404, "Template not found"}
		}
		return 200, t, nil
	})
	on("PUT", "/api/v1/templates/{id}", func(f *fakeAPI, m []string, b map[string]any, _ url.Values) (int, any, *apiErr) {
		t, ok := f.templates[m[1]]
		if !ok {
			return 0, nil, &apiErr{404, "Template not found"}
		}
		if e := f.applyTemplate(t, b); e != nil {
			return 0, nil, e
		}
		return 200, t, nil
	})
	on("DELETE", "/api/v1/templates/{id}", func(f *fakeAPI, m []string, _ map[string]any, _ url.Values) (int, any, *apiErr) {
		if _, ok := f.templates[m[1]]; !ok {
			return 0, nil, &apiErr{404, "Template not found"}
		}
		delete(f.templates, m[1])
		return 200, map[string]any{"message": "Deleted"}, nil
	})
}

func applyMonitor(mon *client.Monitor, b map[string]any) *apiErr {
	if v, ok := str(b, "name"); ok {
		mon.Name = v
	}
	if v, ok := num(b, "intervalSeconds"); ok {
		if v < 300 {
			return &apiErr{400, "intervalSeconds must be at least 300 on this plan"}
		}
		mon.IntervalSeconds = v
	}
	if v, ok := num(b, "timeoutMs"); ok {
		mon.TimeoutMs = v
	}
	if v, ok := num(b, "graceSeconds"); ok {
		mon.GraceSeconds = v
	}
	if v, ok := b["sslCheck"].(bool); ok {
		mon.SSLCheck = v
	}
	if has(b, "expectedStatus") {
		if v, ok := num(b, "expectedStatus"); ok {
			mon.ExpectedStatus = &v
		} else {
			mon.ExpectedStatus = nil
		}
	}
	if has(b, "escalationPolicyId") {
		if v, ok := str(b, "escalationPolicyId"); ok {
			mon.EscalationPolicyID = &v
		} else {
			mon.EscalationPolicyID = nil
		}
	}
	return nil
}

func (f *fakeAPI) applyPolicy(pol *client.EscalationPolicy, b map[string]any) *apiErr {
	if v, ok := str(b, "name"); ok {
		pol.Name = v
	}
	if raw, ok := b["steps"].([]any); ok {
		pol.Steps = nil
		for i, s := range raw {
			sm := s.(map[string]any)
			after, _ := num(sm, "afterMinutes")
			if i == 0 && after != 0 {
				return &apiErr{400, "The first step must be at 0 minutes"}
			}
			ids := []string{}
			for _, id := range sm["alertChannelIds"].([]any) {
				if _, ok := f.channels[id.(string)]; !ok {
					return &apiErr{400, "Unknown alert channel " + id.(string)}
				}
				ids = append(ids, id.(string))
			}
			notify, _ := sm["notifyOwnersAndAdmins"].(bool)
			pol.Steps = append(pol.Steps, client.EscalationStep{AfterMinutes: after, AlertChannelIDs: ids, NotifyOwnersAndAdmins: notify})
		}
	}
	if has(b, "repeatLastStepMinutes") {
		if v, ok := num(b, "repeatLastStepMinutes"); ok {
			pol.RepeatLastStepMinutes = &v
		} else {
			pol.RepeatLastStepMinutes = nil
		}
	}
	if v, ok := b["isDefault"].(bool); ok {
		if v {
			for _, o := range f.policies {
				o.IsDefault = false
			}
		}
		pol.IsDefault = v
	}
	pol.UpdatedAt = "2026-12-27T10:00:01.000Z"
	return nil
}

func (f *fakeAPI) applyPage(pg *client.StatusPage, b map[string]any) *apiErr {
	if v, ok := str(b, "title"); ok {
		pg.Title = v
	}
	if v, ok := str(b, "slug"); ok {
		pg.Slug = v
	}
	if has(b, "description") {
		if v, ok := str(b, "description"); ok {
			pg.Description = &v
		} else {
			pg.Description = nil
		}
	}
	if v, ok := b["isPublished"].(bool); ok {
		pg.IsPublished = v
	}
	if raw, ok := b["monitors"].([]any); ok {
		seen := map[string]bool{}
		mons := []client.StatusPageMonitor{}
		for i, x := range raw {
			xm := x.(map[string]any)
			id, _ := str(xm, "monitorId")
			mon, ok := f.monitors[id]
			if !ok {
				return &apiErr{404, "A monitor is not this tenant’s"}
			}
			if seen[id] {
				return &apiErr{400, "A monitor listed twice"}
			}
			seen[id] = true
			display := mon.Name
			if v, ok := str(xm, "displayName"); ok {
				display = v
			}
			mons = append(mons, client.StatusPageMonitor{MonitorID: id, DisplayName: display, Position: int64(i), MonitorName: mon.Name, MonitorStatus: mon.Status})
		}
		// Answer in a different order than position, as a reminder that
		// the provider must sort.
		for i, j := 0, len(mons)-1; i < j; i, j = i+1, j-1 {
			mons[i], mons[j] = mons[j], mons[i]
		}
		pg.Monitors = mons
	}
	pg.PublicURL = "https://pulsenote.eu/status/" + pg.Slug
	pg.UpdatedAt = "2026-12-27T10:00:01.000Z"
	return nil
}

func (f *fakeAPI) applyTemplate(t *client.Template, b map[string]any) *apiErr {
	t.Name, _ = str(b, "name")
	t.Slug, _ = str(b, "slug")
	t.Body, _ = str(b, "body")
	t.Locale = "en"
	if v, ok := str(b, "locale"); ok {
		t.Locale = v
	}
	for _, o := range f.templates {
		if o.ID != t.ID && o.Slug == t.Slug && o.Locale == t.Locale {
			return &apiErr{409, "A template with this slug and locale exists"}
		}
	}
	if v, ok := str(b, "subject"); ok {
		t.Subject = &v
	} else {
		t.Subject = nil
	}
	return nil
}

func clientAlertChannel(id, kind, name, hint string) client.AlertChannel {
	return client.AlertChannel{ID: id, Type: kind, Name: name, DisplayHint: hint, CreatedAt: "2026-12-27T10:00:00.000Z"}
}

// TestServeFakeAPI is not a test: it serves the fake API on
// $PULSENOTE_FAKE_API_ADDR until interrupted, so the provider can be tried
// with a real `terraform plan` and no account (see "Development" in README.md).
//
//	PULSENOTE_FAKE_API_ADDR=127.0.0.1:18080 go test ./internal/provider -run TestServeFakeAPI -timeout 0
func TestServeFakeAPI(t *testing.T) {
	addr := os.Getenv("PULSENOTE_FAKE_API_ADDR")
	if addr == "" {
		t.Skip("PULSENOTE_FAKE_API_ADDR not set")
	}
	f := newFakeAPI(t)
	t.Logf("fake Pulsenote API on http://%s (API key %s)", addr, fakeAPIKey)
	if err := http.ListenAndServe(addr, http.HandlerFunc(f.serve)); err != nil {
		t.Fatal(err)
	}
}
