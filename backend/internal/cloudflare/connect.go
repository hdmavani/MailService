package cloudflare

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// WorkerScript is the Email Worker (worker/index.js; a test keeps this copy
// identical to it)
//
//go:embed worker.js
var WorkerScript string

// CompatibilityDate matches worker/wrangler.toml
const CompatibilityDate = "2025-01-01"

// SharedWorker is the one Email Worker that serves every domain in a
// Cloudflare account. Each domain's signing secret is its own binding
// (SecretName), so adding a domain adds a secret instead of a Worker.
const SharedWorker = "mailservice-inbound"

// LegacyWorkerPrefix started the one-Worker-per-domain names older versions
// deployed (mailservice-inbound-example-com)
const LegacyWorkerPrefix = "mailservice-inbound-"

// maxWorkerName is Cloudflare's limit on a Worker's name
const maxWorkerName = 63

var workerNamePattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?$`)

// LegacyWorkerName is the per-domain Worker older versions deployed for domain
func LegacyWorkerName(domain string) string {
	return LegacyWorkerPrefix + strings.ReplaceAll(strings.ToLower(domain), ".", "-")
}

// SecretName is the binding that holds domain's signing secret in the shared
// Worker: HMAC_KEY_ and the domain in capitals with "-" as "__" and "." as
// "_" (mail.example-co.com -> HMAC_KEY_MAIL_EXAMPLE__CO_COM). Domain labels
// can't start or end with "-", so the mapping can't collide. worker/index.js
// computes the same name.
func SecretName(domain string) string {
	s := strings.ToUpper(strings.TrimSpace(domain))
	s = strings.ReplaceAll(s, "-", "__")
	return "HMAC_KEY_" + strings.ReplaceAll(s, ".", "_")
}

// Permissions the setup token needs, as Cloudflare's token editor names them.
// The Zone ones belong in a policy whose zone resources include the domain;
// account-level look-alikes (Email Routing Addresses, Email Routing Account
// Rules) don't cover them.
const (
	PermZoneRead     = "Zone: Read"
	PermZoneSettings = "Zone Settings: Edit"
	PermRoutingRules = "Email Routing Rules: Edit"
	PermWorkers      = "Workers: Edit" // "Workers Scripts" before Cloudflare renamed it
)

// zonePerms are granted per zone, in a policy whose resources include the domain
var zonePerms = map[string]bool{PermZoneRead: true, PermZoneSettings: true, PermRoutingRules: true}

// Step is the outcome of one setup step
type Step struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
}

// Setup is what a domain's inbound path needs
type Setup struct {
	Domain     string // the zone's name, e.g. example.com
	HMACSecret string // the domain's signing secret, becomes SecretName(Domain)
	InboundURL string // https://<host>/api/inbound/email, becomes INBOUND_API
	// Worker to deploy to. Empty means SharedWorker. Its code is replaced and
	// this domain's secret added; other domains' secrets stay.
	Worker string
}

// Connect sets up Cloudflare for one domain: find its zone, upload the
// Worker with its secrets, turn on Email Routing, send the catch-all to the
// Worker, and point every enabled address rule at it too, so no address
// bypasses MailService. Each step is safe to repeat. It stops at the first failure and
// returns the steps it ran.
func Connect(ctx context.Context, c *Client, s Setup) ([]Step, bool) {
	var steps []Step
	fail := func(id, title string, err error, perm string) ([]Step, bool) {
		steps = append(steps, Step{ID: id, Title: title, Detail: explain(err, perm, s.Domain)})
		return steps, false
	}
	pass := func(id, title, detail string) {
		steps = append(steps, Step{ID: id, Title: title, OK: true, Detail: detail})
	}

	// 1. The zone, and the account that holds it
	const zoneTitle = "Find the domain on Cloudflare"
	worker := SharedWorker
	if s.Worker != "" {
		if !validWorkerName(s.Worker) {
			return fail("zone", zoneTitle, fmt.Errorf("%q isn't a valid Worker name", s.Worker), "")
		}
		worker = s.Worker
	}
	zone, err := c.FindZone(ctx, s.Domain)
	if err != nil {
		return fail("zone", zoneTitle, err, PermZoneRead)
	}
	if zone == nil {
		return fail("zone", zoneTitle, fmt.Errorf(
			"%s isn't in a Cloudflare account this token can see. Add it to Cloudflare first, or include it in the token's zone resources", s.Domain), "")
	}
	detail := "Found " + zone.Name
	if zone.Status != "" && zone.Status != "active" {
		detail += fmt.Sprintf(" (status %q: mail arrives only once its nameservers point at Cloudflare)", zone.Status)
	}
	pass("zone", zoneTitle, detail)

	// 2. The shared Worker: this domain's secret is added, the others kept
	const workerTitle = "Deploy the Email Worker"
	secret := SecretName(s.Domain)
	err = c.UploadWorker(ctx, zone.AccountID, worker, WorkerScript, map[string]string{
		secret:        s.HMACSecret,
		"INBOUND_API": s.InboundURL,
	}, true)
	if err != nil {
		return fail("worker", workerTitle, err, PermWorkers)
	}
	pass("worker", workerTitle, fmt.Sprintf("Deployed %s with this domain's signing secret (%s; other domains' secrets kept), posting to %s",
		worker, secret, s.InboundURL))

	// 3. Email Routing, which adds the MX and SPF records
	const routingTitle = "Turn on Email Routing"
	settings, err := c.EmailRouting(ctx, zone.ID)
	if err != nil && !isNotFound(err) {
		return fail("routing", routingTitle, err, PermZoneSettings)
	}
	if settings != nil && settings.Enabled {
		pass("routing", routingTitle, "Already on")
	} else {
		settings, err = c.EnableEmailRouting(ctx, zone.ID)
		if err != nil {
			return fail("routing", routingTitle, err, PermZoneSettings)
		}
		if !settings.Enabled {
			return fail("routing", routingTitle, fmt.Errorf(
				"Cloudflare reports Email Routing as %q. Open Compute › Email Service › Email Routing for %s in Cloudflare to fix its DNS records (often MX records from a previous provider), then run this again",
				settings.Status, zone.Name), "")
		}
		pass("routing", routingTitle, "Turned on; Cloudflare added its MX and SPF records")
	}

	// 4. The catch-all rule
	const ruleTitle = "Send every address to the Worker"
	current, err := c.CatchAllRule(ctx, zone.ID)
	if err != nil && !isNotFound(err) {
		return fail("catch_all", ruleTitle, err, PermRoutingRules)
	}
	if sendsTo(current, worker) {
		pass("catch_all", ruleTitle, "Already sends to "+worker)
	} else {
		if err := c.SendCatchAllToWorker(ctx, zone.ID, worker); err != nil {
			return fail("catch_all", ruleTitle, err, PermRoutingRules)
		}
		detail = "Catch-all now sends to " + worker
		if prev := describe(current); prev != "" {
			detail += " (it used to " + prev + ")"
		}
		pass("catch_all", ruleTitle, detail)
	}

	// 5. Address rules. Cloudflare checks them before the catch-all, so one
	// that forwards or drops an address would take that mail elsewhere.
	const rulesTitle = "Send every address rule to the Worker"
	rules, err := c.RoutingRules(ctx, zone.ID)
	if err != nil && !isNotFound(err) {
		return fail("rules", rulesTitle, err, PermRoutingRules)
	}
	var moved, disabled []string
	for _, r := range rules {
		if isCatchAllRule(r) || ruleSendsTo(r, worker) {
			continue
		}
		if !r.Enabled {
			// Not routing anything now; leave it as the operator set it
			disabled = append(disabled, ruleAddress(r))
			continue
		}
		prev := describeActions(r.Actions)
		r.Actions = []RuleAction{{Type: "worker", Value: []string{worker}}}
		if err := c.UpdateRule(ctx, zone.ID, r); err != nil {
			if len(moved) > 0 {
				err = fmt.Errorf("%w (already moved: %s)", err, strings.Join(moved, "; "))
			}
			return fail("rules", rulesTitle, err, PermRoutingRules)
		}
		moved = append(moved, ruleAddress(r)+" (used to "+prev+")")
	}
	switch {
	case len(moved) == 0:
		detail = "No address rule sends mail elsewhere; every address goes to " + worker
	default:
		detail = fmt.Sprintf("Now sends to %s: %s", worker, strings.Join(moved, "; "))
	}
	if len(disabled) > 0 {
		detail += fmt.Sprintf(". Left %d disabled rule(s) as they are (%s); if you turn one on, it takes that address away from MailService",
			len(disabled), strings.Join(disabled, ", "))
	}
	// An older version's per-domain Worker no longer gets this domain's mail
	if legacy := LegacyWorkerName(s.Domain); legacy != worker {
		if names, err := c.WorkerNames(ctx, zone.AccountID); err == nil && slices.Contains(names, legacy) {
			detail += ". The old Worker " + legacy + " no longer receives mail; you can delete it in Workers & Pages"
		}
	}
	pass("rules", rulesTitle, detail)
	return steps, true
}

// isCatchAllRule reports whether r is the catch-all, which step 4 handles
func isCatchAllRule(r Rule) bool {
	for _, m := range r.Matchers {
		if m.Type == "all" {
			return true
		}
	}
	return false
}

// ruleSendsTo reports whether r hands mail to worker and nothing else
func ruleSendsTo(r Rule, worker string) bool {
	return len(r.Actions) == 1 && r.Actions[0].Type == "worker" &&
		len(r.Actions[0].Value) == 1 && r.Actions[0].Value[0] == worker
}

// ruleAddress names the address a rule matches, for the record
func ruleAddress(r Rule) string {
	var addrs []string
	for _, m := range r.Matchers {
		if m.Value != "" {
			addrs = append(addrs, m.Value)
		}
	}
	if len(addrs) == 0 {
		if r.Name != "" {
			return r.Name
		}
		return "rule " + r.RuleID()
	}
	return strings.Join(addrs, ", ")
}

// sendsTo reports whether rule is enabled and hands mail to worker
func sendsTo(rule *CatchAll, worker string) bool {
	if rule == nil || !rule.Enabled || len(rule.Actions) != 1 {
		return false
	}
	a := rule.Actions[0]
	return a.Type == "worker" && len(a.Value) == 1 && a.Value[0] == worker
}

// describe says what an enabled catch-all rule did, for the record
func describe(rule *CatchAll) string {
	if rule == nil || !rule.Enabled {
		return ""
	}
	return describeActions(rule.Actions)
}

// describeActions says what a rule's actions did, for the record
func describeActions(actions []RuleAction) string {
	if len(actions) == 0 {
		return "do nothing"
	}
	a := actions[0]
	switch a.Type {
	case "forward":
		return "forward to " + strings.Join(a.Value, ", ")
	case "worker":
		return "send to Worker " + strings.Join(a.Value, ", ")
	case "drop":
		return "drop mail"
	}
	return a.Type
}

func isNotFound(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.NotFound
}

// explain turns err into a message for the operator, naming the permission
// the token lacks when Cloudflare refused it, and where it has to be granted
func explain(err error, perm, domain string) string {
	msg := err.Error()
	if perm == "" || !IsDenied(err) {
		return msg
	}
	// Editing the token in Cloudflare keeps its value, so a saved token
	// needs no change here: fix it there and connect again
	const fix = ". To fix it, open the token in Cloudflare (My Profile › API Tokens, or Manage Account › API Tokens), " +
		"choose Edit, %s, save, and connect again; the token keeps working, nothing to change here"
	if zonePerms[perm] {
		return msg + ". The token needs " + perm + " for " + domain + ", in a zone policy (account permissions such as " +
			"Email Routing Addresses don't cover it)" +
			fmt.Sprintf(fix, "add "+domain+" (or All zones) to the zone policy's resources and make sure it has "+perm)
	}
	return msg + ". The token needs " + perm + " for the account that holds " + domain +
		fmt.Sprintf(fix, "add "+perm+" to its account policy for that account")
}
