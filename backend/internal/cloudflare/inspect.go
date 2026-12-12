package cloudflare

import (
	"context"
	"fmt"
	"slices"
	"strings"
)

// WorkerInfo is an Email Worker a domain could use
type WorkerInfo struct {
	Name string `json:"name"`
	// It has INBOUND_API and a signing secret: a MailService Email Worker.
	// Reusing it adds this domain's secret and keeps the others.
	MailService bool `json:"mailservice"`
	// What sends mail to it in this domain: "catch-all" and addresses
	Routes []string `json:"routes"`
	// It already exists in the account (false for the name a new one would get)
	Exists bool `json:"exists"`
}

// EmailSetup is how a domain's mail is set up in Cloudflare today
type EmailSetup struct {
	Zone           string `json:"zone"`
	ZoneStatus     string `json:"zone_status"`
	RoutingEnabled bool   `json:"routing_enabled"`
	RoutingStatus  string `json:"routing_status,omitempty"`
	// What the catch-all does now, e.g. "forward to me@gmail.com"; "" when off
	CatchAll string `json:"catch_all"`
	// Enabled address rules, and how many already send to a Worker
	Rules       int `json:"rules"`
	RulesWorker int `json:"rules_worker"`
	// Workers the domain's routing uses now, then the shared MailService Worker
	Workers []WorkerInfo `json:"workers"`
	// The Worker to use: always the shared one, so every domain uses one Worker
	Suggested string `json:"suggested"`
}

// Inspect reads a domain's Email Routing and the Workers it uses, without
// changing anything
func Inspect(ctx context.Context, c *Client, domain string) (*EmailSetup, error) {
	defaultName := SharedWorker
	zone, err := c.FindZone(ctx, domain)
	if err != nil {
		return nil, fmt.Errorf("%s", explain(err, PermZoneRead, domain))
	}
	if zone == nil {
		return nil, fmt.Errorf("%s isn't in a Cloudflare account this token can see", domain)
	}
	out := &EmailSetup{Zone: zone.Name, ZoneStatus: zone.Status}

	// Routing state; a zone without Email Routing yet answers 404 here
	if settings, err := c.EmailRouting(ctx, zone.ID); err == nil && settings != nil {
		out.RoutingEnabled, out.RoutingStatus = settings.Enabled, settings.Status
	} else if err != nil && !isNotFound(err) {
		return nil, fmt.Errorf("%s", explain(err, PermZoneSettings, domain))
	}

	routes := map[string][]string{} // worker name -> what routes to it
	var order []string
	addRoute := func(worker, from string) {
		if _, ok := routes[worker]; !ok {
			order = append(order, worker)
		}
		routes[worker] = append(routes[worker], from)
	}

	catchAll, err := c.CatchAllRule(ctx, zone.ID)
	if err != nil && !isNotFound(err) {
		return nil, fmt.Errorf("%s", explain(err, PermRoutingRules, domain))
	}
	out.CatchAll = describe(catchAll)
	if catchAll != nil && catchAll.Enabled {
		for _, a := range catchAll.Actions {
			if a.Type == "worker" {
				for _, w := range a.Value {
					addRoute(w, "catch-all")
				}
			}
		}
	}

	rules, err := c.RoutingRules(ctx, zone.ID)
	if err != nil && !isNotFound(err) {
		return nil, fmt.Errorf("%s", explain(err, PermRoutingRules, domain))
	}
	for _, r := range rules {
		if !r.Enabled || isCatchAllRule(r) {
			continue
		}
		out.Rules++
		for _, a := range r.Actions {
			if a.Type == "worker" {
				out.RulesWorker++
				for _, w := range a.Value {
					addRoute(w, ruleAddress(r))
				}
			}
		}
	}

	// Which Workers exist, and which of them are MailService Workers. Listing
	// needs Workers access; without it, assume the routed ones exist.
	existing, listErr := c.WorkerNames(ctx, zone.AccountID)
	exists := func(name string) bool {
		return listErr != nil && name != defaultName || slices.Contains(existing, name)
	}
	if !slices.Contains(order, defaultName) {
		order = append(order, defaultName)
	}
	for _, name := range order {
		info := WorkerInfo{Name: name, Routes: routes[name], Exists: exists(name)}
		if info.Routes == nil {
			info.Routes = []string{}
		}
		if info.Exists {
			if names, err := c.WorkerBindingNames(ctx, zone.AccountID, name); err == nil {
				info.MailService = slices.Contains(names, "INBOUND_API") && slices.ContainsFunc(names, func(n string) bool {
					return n == "HMAC_KEY" || strings.HasPrefix(n, "HMAC_KEY_")
				})
			}
		}
		out.Workers = append(out.Workers, info)
	}

	out.Suggested = defaultName
	return out, nil
}

// validWorkerName reports whether name can be deployed to
func validWorkerName(name string) bool {
	return len(name) <= maxWorkerName && workerNamePattern.MatchString(name)
}
