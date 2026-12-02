package provider

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// fakeAPI is an in-memory CloudXino API, enough for the provider's resources. It normalizes input
// the way the real API does (firewall ports and addresses, key comments), so tests catch diffs.
type fakeAPI struct {
	mu           sync.Mutex
	seq          int
	keys         map[string]map[string]any
	fws          map[string]map[string]any
	zones        map[string]map[string]any
	records      map[string]map[string]any // id -> record (with "zone_id")
	servers      map[string]map[string]any
	polls        map[string]int // server id -> GETs since a change (drives status transitions)
	lbs          map[string]map[string]any
	rips         map[string]map[string]any
	vpcs         map[string]map[string]any
	vols         map[string]map[string]any
	dbs          map[string]map[string]any
	dbUsers      map[string]map[string]any // "db/user" -> user
	buckets      map[string]map[string]any
	regs         map[string]map[string]any
	projects     map[string]map[string]any
	apikeys      map[string]map[string]any
	ripsOff      bool // reserved IPs turned off: every create answers 503 unavailable
	clusters     map[string]map[string]any
	pools        map[string]map[string]any // pool id -> pool (with "cluster_id")
	clusterFails bool                      // new clusters end in "error" instead of "active"
	mcs          *fakeMCS                  // container hosts (fake_container_hosts_test.go)
	srv          *httptest.Server
}

func newFakeAPI(t *testing.T) *fakeAPI {
	f := &fakeAPI{
		keys: map[string]map[string]any{}, fws: map[string]map[string]any{}, zones: map[string]map[string]any{},
		records: map[string]map[string]any{}, servers: map[string]map[string]any{}, polls: map[string]int{},
		lbs: map[string]map[string]any{}, rips: map[string]map[string]any{}, vpcs: map[string]map[string]any{}, vols: map[string]map[string]any{}, dbs: map[string]map[string]any{}, dbUsers: map[string]map[string]any{},
		buckets: map[string]map[string]any{}, regs: map[string]map[string]any{},
		projects: map[string]map[string]any{
			"p1": {"id": "p1", "name": "Default", "is_default": true},
			"p2": {"id": "p2", "name": "Staging", "is_default": false},
		},
		apikeys:  map[string]map[string]any{},
		clusters: map[string]map[string]any{}, pools: map[string]map[string]any{},
	}
	f.mcs = newFakeMCS()
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	t.Setenv("CLOUDXINO_TOKEN", "cxk_test")
	t.Setenv("CLOUDXINO_API_URL", f.srv.URL+"/api")
	waitInterval = 1
	clusterWaitInterval = 1
	return f
}

func (f *fakeAPI) id(prefix string) string {
	f.seq++
	return fmt.Sprintf("%s-%04d", prefix, f.seq)
}

func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func notFound(w http.ResponseWriter) {
	reply(w, 404, map[string]any{"detail": "Not found", "code": "not_found"})
}

func (f *fakeAPI) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var body map[string]any
	_ = json.NewDecoder(r.Body).Decode(&body)
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/v1/"), "/")
	switch {
	case parts[0] == "users" && parts[1] == "me":
		reply(w, 200, map[string]any{"id": "u1", "email": "dev@example.com", "organization": map[string]any{"id": "o1", "name": "Acme", "role": "owner"},
			"api_key": map[string]any{"name": "ci", "role": "developer"}})
	case parts[0] == "ssh-keys":
		f.sshKeys(w, r, parts, body)
	case parts[0] == "firewalls":
		f.firewalls(w, r, parts, body)
	case parts[0] == "dns":
		f.dns(w, r, parts[1:], body)
	case parts[0] == "mc2":
		f.mc2(w, r, parts, body)
	case parts[0] == "load-balancers":
		f.loadBalancers(w, r, parts, body)
	case parts[0] == "mrds":
		f.databases(w, r, parts, body)
	case parts[0] == "ms3":
		f.bucketAPI(w, r, parts, body)
	case parts[0] == "registries" && !(len(parts) == 1 && r.Method == "GET"):
		f.registryAPI(w, r, parts, body)
	case parts[0] == "projects":
		f.projectAPI(w, r, parts, body)
	case parts[0] == "api" && len(parts) >= 2 && parts[1] == "keys":
		f.apiKeyAPI(w, r, parts[2:], body)
	case parts[0] == "mpvc":
		f.volumes(w, r, parts, body)
	case parts[0] == "vpcs":
		f.vpcAPI(w, r, parts, body)
	case parts[0] == "reserved-ips":
		f.reservedIPs(w, r, parts, body)
	case parts[0] == "clusters":
		f.k8sClusters(w, r, parts, body)
	case parts[0] == "container-hosts":
		f.containerHosts(w, r, parts, body)
	case parts[0] == "registries" && len(parts) == 1 && r.Method == "GET":
		reply(w, 200, f.mcs.registries)
	default:
		notFound(w)
	}
}

func (f *fakeAPI) sshKeys(w http.ResponseWriter, r *http.Request, parts []string, body map[string]any) {
	if len(parts) == 1 {
		switch r.Method {
		case "GET":
			out := []map[string]any{}
			for _, k := range f.keys {
				if n := r.URL.Query().Get("name"); n != "" && k["name"] != n {
					continue
				}
				out = append(out, k)
			}
			reply(w, 200, out)
		case "POST":
			fields := strings.Fields(body["public_key"].(string))
			k := map[string]any{"id": f.id("key"), "name": body["name"], "public_key": fields[0] + " " + fields[1], "fingerprint": "SHA256:" + fields[1][len(fields[1])-6:]}
			f.keys[k["id"].(string)] = k
			reply(w, 201, k)
		}
		return
	}
	k, ok := f.keys[parts[1]]
	if !ok {
		notFound(w)
		return
	}
	switch r.Method {
	case "GET":
		reply(w, 200, k)
	case "PATCH":
		k["name"] = body["name"]
		reply(w, 200, k)
	case "DELETE":
		delete(f.keys, parts[1])
		w.WriteHeader(204)
	}
}

func normRules(v any, key string) []map[string]any {
	out := []map[string]any{}
	list, _ := v.([]any)
	for _, raw := range list {
		r := raw.(map[string]any)
		proto := r["protocol"].(string)
		ports, _ := r["ports"].(string)
		var addrs []string
		for _, a := range r[key].([]any) {
			addrs = append(addrs, a.(string))
		}
		out = append(out, map[string]any{"protocol": proto, "ports": canonicalPorts(ports, proto), key: canonicalAddresses(addrs)})
	}
	return out
}

func strList(v any) []string {
	out := []string{}
	if list, ok := v.([]any); ok {
		for _, x := range list {
			out = append(out, x.(string))
		}
	}
	return out
}

func (f *fakeAPI) firewalls(w http.ResponseWriter, r *http.Request, parts []string, body map[string]any) {
	if len(parts) == 1 {
		fw := map[string]any{"id": f.id("fw"), "name": body["name"], "status": "active", "server_count": 0,
			"inbound_rules": normRules(body["inbound_rules"], "sources"),
			"server_ids":    strList(body["server_ids"]), "tags": strList(body["tags"])}
		if body["outbound_rules"] == nil {
			fw["outbound_rules"] = []map[string]any{{"protocol": "tcp", "ports": "all", "destinations": []string{"0.0.0.0/0"}}}
		} else {
			fw["outbound_rules"] = normRules(body["outbound_rules"], "destinations")
		}
		f.fws[fw["id"].(string)] = fw
		reply(w, 201, fw)
		return
	}
	fw, ok := f.fws[parts[1]]
	if !ok {
		notFound(w)
		return
	}
	switch r.Method {
	case "GET":
		reply(w, 200, fw)
	case "PATCH":
		if v, ok := body["name"]; ok {
			fw["name"] = v
		}
		if v, ok := body["inbound_rules"]; ok {
			fw["inbound_rules"] = normRules(v, "sources")
		}
		if v, ok := body["outbound_rules"]; ok {
			fw["outbound_rules"] = normRules(v, "destinations")
		}
		if v, ok := body["server_ids"]; ok {
			fw["server_ids"] = strList(v)
		}
		if v, ok := body["tags"]; ok {
			fw["tags"] = strList(v)
		}
		reply(w, 200, fw)
	case "DELETE":
		delete(f.fws, parts[1])
		reply(w, 200, map[string]any{"message": "deleted"})
	}
}

func (f *fakeAPI) zoneView(z map[string]any, rec map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range z {
		out[k] = v
	}
	recs := []map[string]any{}
	for _, rr := range f.records {
		if rr["zone_id"] == z["id"] {
			recs = append(recs, rr)
		}
	}
	out["records"] = recs
	if rec != nil {
		out["record"] = rec
	}
	return out
}

func (f *fakeAPI) dns(w http.ResponseWriter, r *http.Request, parts []string, body map[string]any) {
	// parts: zones[/id[/records[/rid]]]
	if len(parts) == 1 {
		if r.Method == "POST" {
			z := map[string]any{"id": f.id("zone"), "name": strings.ToLower(strings.TrimSuffix(body["name"].(string), ".")), "status": "pending",
				"nameservers": []string{"dns1.cloudxino.com", "dns2.cloudxino.com"}}
			f.zones[z["id"].(string)] = z
			reply(w, 201, f.zoneView(z, nil))
			return
		}
		out := []map[string]any{}
		for _, z := range f.zones {
			out = append(out, z)
		}
		reply(w, 200, out)
		return
	}
	z, ok := f.zones[parts[1]]
	if !ok {
		notFound(w)
		return
	}
	if len(parts) == 2 {
		if r.Method == "DELETE" {
			delete(f.zones, parts[1])
			reply(w, 200, map[string]any{"message": "deleted"})
			return
		}
		reply(w, 200, f.zoneView(z, nil))
		return
	}
	setRec := func(rec map[string]any) {
		name, _ := body["name"].(string)
		if name == "" {
			name = "@"
		}
		rec["name"], rec["type"], rec["content"] = strings.ToLower(name), strings.ToUpper(body["type"].(string)), body["content"]
		rec["ttl"] = body["ttl"]
		if rec["ttl"] == nil {
			rec["ttl"] = 3600
		}
		rec["priority"] = body["priority"]
		rec["fqdn"] = strings.TrimPrefix(strings.ToLower(name)+".", "@.") + z["name"].(string)
	}
	if len(parts) == 3 && r.Method == "POST" {
		rec := map[string]any{"id": f.id("rec"), "zone_id": z["id"]}
		setRec(rec)
		f.records[rec["id"].(string)] = rec
		reply(w, 201, f.zoneView(z, rec))
		return
	}
	rec, ok := f.records[parts[3]]
	if !ok || rec["zone_id"] != z["id"] {
		notFound(w)
		return
	}
	switch r.Method {
	case "GET":
		reply(w, 200, rec)
	case "PATCH":
		setRec(rec)
		reply(w, 200, f.zoneView(z, rec))
	case "DELETE":
		delete(f.records, parts[3])
		reply(w, 200, f.zoneView(z, nil))
	}
}

var sizes = map[string][3]int{"s-1vcpu-1gb": {1, 1024, 25}, "s-2vcpu-2gb": {2, 2048, 50}}

func (f *fakeAPI) mc2(w http.ResponseWriter, r *http.Request, parts []string, body map[string]any) {
	if len(parts) == 1 {
		switch r.Method {
		case "GET":
			out := []map[string]any{}
			for _, s := range f.servers {
				out = append(out, s)
			}
			reply(w, 200, out)
		case "POST":
			if body["size"] == "nope" {
				reply(w, 422, map[string]any{"detail": "Unknown size 'nope'", "code": "validation_error"})
				return
			}
			spec := sizes[body["size"].(string)]
			region, _ := body["region"].(string)
			if region == "" {
				region = "dhaka-1"
			}
			project, _ := body["project_id"].(string)
			if project == "" {
				project = "p1"
			}
			s := map[string]any{"id": f.id("srv"), "name": body["name"], "image": body["image"], "size": body["size"], "region": region,
				"status": "creating", "ip_type": body["ip_type"], "login_method": body["login_method"], "project_id": project,
				"tags": strList(body["tags"]), "ssh_key_ids": strList(body["ssh_key_ids"]), "cpu": spec[0], "memory": spec[1], "disk": spec[2]}
			f.joinVPC(s, body["vpc_id"])
			f.servers[s["id"].(string)] = s
			reply(w, 201, s)
		}
		return
	}
	s, ok := f.servers[parts[1]]
	if !ok {
		notFound(w)
		return
	}
	if len(parts) == 3 && parts[2] == "backup-policy" {
		days := 7
		if v, ok := body["keep_days"].(float64); ok {
			days = int(v)
		}
		s["backup_policy"] = map[string]any{"daily": body["daily"], "keep_days": days}
		reply(w, 200, s["backup_policy"])
		return
	}
	if len(parts) == 3 && parts[2] == "vpc" {
		f.joinVPC(s, body["vpc_id"])
		reply(w, 202, map[string]any{"to": body["vpc_id"], "pending": true})
		return
	}
	if len(parts) == 3 && parts[2] == "resize" {
		s["status"], s["resize"], s["size"] = "resizing", map[string]any{"to": body["size"]}, body["size"]
		f.polls[parts[1]] = 0
		reply(w, 200, map[string]any{"message": "Resize started", "status": "resizing"})
		return
	}
	switch r.Method {
	case "GET":
		// creating/resizing finish on the second look, deleting disappears on the second look
		f.polls[parts[1]]++
		if f.polls[parts[1]] >= 2 {
			switch s["status"] {
			case "creating", "resizing":
				spec := sizes[s["size"].(string)]
				s["status"], s["resize"], s["ip_address"], s["cpu"], s["memory"], s["disk"] = "running", nil, "203.0.113.20", spec[0], spec[1], spec[2]
			case "deleting":
				delete(f.servers, parts[1])
				notFound(w)
				return
			}
		}
		reply(w, 200, s)
	case "PATCH":
		if v, ok := body["name"]; ok {
			s["name"] = v
		}
		if v, ok := body["tags"]; ok {
			s["tags"] = strList(v)
		}
		reply(w, 200, s)
	case "DELETE":
		s["status"] = "deleting"
		f.polls[parts[1]] = 0
		reply(w, 200, map[string]any{"message": "CC2 instance deletion started"})
	}
}

func (f *fakeAPI) loadBalancers(w http.ResponseWriter, r *http.Request, parts []string, body map[string]any) {
	set := func(lb map[string]any) {
		for _, k := range []string{"name", "algorithm", "forwarding_rules", "health_check", "target_ids"} {
			if v, ok := body[k]; ok && v != nil {
				lb[k] = v
			}
		}
		if lb["health_check"] == nil {
			lb["health_check"] = map[string]any{"protocol": "tcp", "port": nil, "path": "/"}
		}
		// like the real API: a check without a port uses the first rule's target port
		if hc := lb["health_check"].(map[string]any); hc["port"] == nil {
			if rules, _ := lb["forwarding_rules"].([]any); len(rules) > 0 {
				hc["port"] = rules[0].(map[string]any)["target_port"]
			}
		}
		if lb["algorithm"] == nil {
			lb["algorithm"] = "round_robin"
		}
		for _, raw := range lb["forwarding_rules"].([]any) {
			rule := raw.(map[string]any)
			if rule["target_protocol"] == nil {
				rule["target_protocol"] = rule["entry_protocol"]
			}
		}
	}
	if len(parts) == 1 {
		lb := map[string]any{"id": f.id("lb"), "region": "dhaka-1", "status": "active", "ip_address": "203.0.113.50", "target_ids": []string{}}
		set(lb)
		f.lbs[lb["id"].(string)] = lb
		reply(w, 201, lb)
		return
	}
	lb, ok := f.lbs[parts[1]]
	if !ok {
		notFound(w)
		return
	}
	switch r.Method {
	case "GET":
		reply(w, 200, lb)
	case "PATCH":
		set(lb)
		reply(w, 200, lb)
	case "DELETE":
		delete(f.lbs, parts[1])
		reply(w, 200, map[string]any{"message": "deleted"})
	}
}

// reservedIPs: region "full" has no free address (503 unavailable, as when the feature is off).
func (f *fakeAPI) reservedIPs(w http.ResponseWriter, r *http.Request, parts []string, body map[string]any) {
	assign := func(rip map[string]any, serverID string) bool {
		s, ok := f.servers[serverID]
		if !ok {
			reply(w, 404, map[string]any{"detail": "CC2 server not found", "code": "not_found"})
			return false
		}
		if s["region"] != rip["region"] {
			reply(w, 409, map[string]any{"detail": "The server is in another region", "code": "conflict"})
			return false
		}
		rip["server_id"], rip["target_id"], rip["target_type"], rip["assigned_to"], rip["status"] = serverID, serverID, "mc2", s["name"], "assigned"
		rip["load_balancer_id"] = nil
		return true
	}
	assignLB := func(rip map[string]any, lbID string) bool {
		lb, ok := f.lbs[lbID]
		if !ok {
			reply(w, 404, map[string]any{"detail": "Load balancer not found", "code": "not_found"})
			return false
		}
		if lb["region"] != rip["region"] {
			reply(w, 409, map[string]any{"detail": "The load balancer is in another region", "code": "conflict"})
			return false
		}
		rip["load_balancer_id"], rip["target_id"], rip["target_type"], rip["assigned_to"], rip["status"] = lbID, lbID, "load_balancer", lb["name"], "assigned"
		rip["server_id"] = nil
		return true
	}
	if len(parts) == 1 {
		switch r.Method {
		case "GET":
			out := []map[string]any{}
			for _, rip := range f.rips {
				if a := r.URL.Query().Get("ip_address"); a != "" && rip["ip_address"] != a {
					continue
				}
				out = append(out, rip)
			}
			reply(w, 200, out)
		case "POST":
			region, _ := body["region"].(string)
			if region == "" {
				region = "dhaka-1"
			}
			if region == "full" || f.ripsOff {
				reply(w, 503, map[string]any{"detail": "Reserved IPs are not available right now", "code": "unavailable"})
				return
			}
			project, _ := body["project_id"].(string)
			if project == "" {
				project = "p1"
			}
			id := f.id("rip")
			rip := map[string]any{"id": id, "ip_address": fmt.Sprintf("198.51.100.%d", f.seq), "region": region, "project_id": project,
				"status": "available", "server_id": nil, "target_id": nil, "target_type": nil}
			if sid, _ := body["server_id"].(string); sid != "" && !assign(rip, sid) {
				return
			}
			f.rips[id] = rip
			reply(w, 201, rip)
		}
		return
	}
	rip, ok := f.rips[parts[1]]
	if !ok {
		notFound(w)
		return
	}
	switch {
	case r.Method == "GET":
		reply(w, 200, rip)
	case r.Method == "DELETE":
		delete(f.rips, parts[1])
		w.WriteHeader(204)
	case len(parts) == 3 && parts[2] == "assign":
		sid, _ := body["server_id"].(string)
		lid, _ := body["load_balancer_id"].(string)
		if (sid == "") == (lid == "") {
			reply(w, 422, map[string]any{"detail": "Give exactly one of server_id, load_balancer_id, cks_load_balancer_id", "code": "validation_error"})
			return
		}
		if sid != "" && assign(rip, sid) || lid != "" && assignLB(rip, lid) {
			reply(w, 200, rip)
		}
	case len(parts) == 3 && parts[2] == "unassign":
		rip["server_id"], rip["target_id"], rip["target_type"], rip["assigned_to"], rip["status"] = nil, nil, nil, nil, "available"
		rip["load_balancer_id"] = nil
		reply(w, 200, rip)
	}
}

// k8sClusters: pending/updating clusters are active on the second look, deleting ones are gone
// on the second look; kubeconfig and pool changes need an active cluster, like the real API.
func (f *fakeAPI) k8sClusters(w http.ResponseWriter, r *http.Request, parts []string, body map[string]any) {
	if len(parts) == 1 {
		switch r.Method {
		case "GET":
			out := []map[string]any{}
			for _, c := range f.clusters {
				out = append(out, c)
			}
			reply(w, 200, out)
		case "POST":
			if body["node_size"] == "nope" {
				reply(w, 400, map[string]any{"detail": "Unknown node size nope", "code": "bad_request"})
				return
			}
			str := func(k, def string) string {
				if v, _ := body[k].(string); v != "" {
					return v
				}
				return def
			}
			ingress, ok := body["ingress"].(bool)
			if !ok {
				ingress = true
			}
			count := 2.0
			if v, ok := body["node_count"].(float64); ok {
				count = v
			}
			id := f.id("cks")
			c := map[string]any{"id": id, "name": body["name"], "kubernetes_version": str("kubernetes_version", "1.36.5"),
				"region": str("region", "dhaka-1"), "status": "pending", "project_id": str("project_id", "p1"),
				"organization_id": "o1", "ingress": ingress, "api_endpoint": nil, "error_message": nil,
				"created_at": "2026-11-16T10:00:00"}
			f.clusters[id] = c
			pid := f.id("np")
			f.pools[pid] = map[string]any{"id": pid, "name": "default", "cluster_id": id, "size_slug": body["node_size"],
				"count": count, "min_count": count, "max_count": count, "status": "pending"}
			reply(w, 201, c)
		}
		return
	}
	c, ok := f.clusters[parts[1]]
	if !ok {
		reply(w, 404, map[string]any{"detail": "Cluster not found", "code": "not_found"})
		return
	}
	id := parts[1]
	switch {
	case len(parts) == 2 && r.Method == "GET":
		f.polls[id]++
		if f.polls[id] >= 2 {
			switch c["status"] {
			case "pending", "provisioning", "updating":
				if f.clusterFails {
					c["status"], c["error_message"] = "error", "no capacity in dhaka-1"
					break
				}
				c["status"], c["api_endpoint"] = "active", "https://k8s.example.com:6401"
				for _, p := range f.pools {
					if p["cluster_id"] == id {
						p["status"] = "active"
					}
				}
			case "deleting":
				delete(f.clusters, id)
				for pid, p := range f.pools {
					if p["cluster_id"] == id {
						delete(f.pools, pid)
					}
				}
				reply(w, 404, map[string]any{"detail": "Cluster not found", "code": "not_found"})
				return
			}
		}
		reply(w, 200, c)
	case len(parts) == 2 && r.Method == "DELETE":
		c["status"] = "deleting"
		f.polls[id] = 0
		reply(w, 200, map[string]any{"message": "Cluster deletion started"})
	case len(parts) == 3 && parts[2] == "settings":
		if v, ok := body["name"]; ok {
			c["name"] = v
		}
		if v, ok := body["project_id"]; ok {
			c["project_id"] = v
		}
		reply(w, 200, c)
	case len(parts) == 3 && parts[2] == "kubeconfig":
		if c["status"] != "active" {
			reply(w, 400, map[string]any{"detail": fmt.Sprintf("Cluster is not active (status: %s).", c["status"]), "code": "bad_request"})
			return
		}
		w.Header().Set("Content-Type", "application/yaml")
		_, _ = fmt.Fprintf(w, "apiVersion: v1\nkind: Config\nclusters:\n- name: %s\n  cluster:\n    server: %s\n", c["name"], c["api_endpoint"])
	case len(parts) == 3 && parts[2] == "nodepools" && r.Method == "GET":
		out := []map[string]any{}
		for _, p := range f.pools {
			if p["cluster_id"] == id {
				out = append(out, p)
			}
		}
		reply(w, 200, out)
	case len(parts) == 3 && parts[2] == "nodepools" && r.Method == "POST":
		count := 2.0
		if v, ok := body["count"].(float64); ok {
			count = v
		}
		pid := f.id("np")
		p := map[string]any{"id": pid, "name": body["name"], "cluster_id": id, "size_slug": body["node_size"],
			"count": count, "min_count": count, "max_count": count, "auto_scaling": false, "status": "pending",
			"labels": body["labels"], "taints": body["taints"]}
		if a, ok := body["autoscaling"].(map[string]any); ok && a["enabled"] == true {
			p["auto_scaling"], p["min_count"], p["max_count"] = true, a["min"], a["max"]
		}
		f.pools[pid] = p
		c["status"] = "updating"
		f.polls[id] = 0
		reply(w, 201, p)
	case len(parts) == 4 && parts[2] == "nodepools" && r.Method == "DELETE":
		if _, ok := f.pools[parts[3]]; !ok {
			reply(w, 404, map[string]any{"detail": "Node pool not found", "code": "not_found"})
			return
		}
		delete(f.pools, parts[3])
		c["status"] = "updating"
		f.polls[id] = 0
		reply(w, 200, map[string]any{"message": "Node pool deleted"})
	case len(parts) == 4 && parts[2] == "nodepools" && r.Method == "PATCH":
		p, ok := f.pools[parts[3]]
		if !ok || p["cluster_id"] != id {
			reply(w, 404, map[string]any{"detail": "Node pool not found", "code": "not_found"})
			return
		}
		if c["status"] != "active" {
			reply(w, 409, map[string]any{"detail": "The cluster is " + c["status"].(string), "code": "conflict"})
			return
		}
		if v, ok := body["count"]; ok {
			p["count"], p["min_count"], p["max_count"], p["status"] = v, v, v, "scaling"
		}
		for _, k := range []string{"labels", "taints"} {
			if v, ok := body[k]; ok {
				p[k] = v
			}
		}
		if a, ok := body["autoscaling"].(map[string]any); ok {
			p["auto_scaling"] = a["enabled"]
			if a["enabled"] == true {
				p["min_count"], p["max_count"] = a["min"], a["max"]
			} else {
				p["min_count"], p["max_count"] = p["count"], p["count"]
			}
		}
		c["status"] = "updating"
		f.polls[id] = 0
		reply(w, 200, p)
	default:
		notFound(w)
	}
}

// joinVPC puts a server in a VPC (nil: takes it out) and gives it the next address there.
func (f *fakeAPI) joinVPC(s map[string]any, vpcID any) {
	id, _ := vpcID.(string)
	if id == "" {
		s["vpc_id"], s["vpc_ip"] = nil, nil
		return
	}
	f.seq++
	s["vpc_id"], s["vpc_ip"] = id, fmt.Sprintf("10.10.0.%d", f.seq)
}

func (f *fakeAPI) vpcView(v map[string]any) map[string]any {
	out := map[string]any{}
	for k, val := range v {
		out[k] = val
	}
	members := []map[string]any{}
	for _, s := range f.servers {
		if s["vpc_id"] == v["id"] {
			members = append(members, map[string]any{"id": s["id"], "name": s["name"], "status": s["status"], "private_ip": s["vpc_ip"]})
		}
	}
	out["members"], out["member_count"] = members, len(members)
	return out
}

func (f *fakeAPI) vpcAPI(w http.ResponseWriter, r *http.Request, parts []string, body map[string]any) {
	if len(parts) == 1 {
		switch r.Method {
		case "GET":
			out := []map[string]any{}
			for _, v := range f.vpcs {
				out = append(out, f.vpcView(v))
			}
			reply(w, 200, out)
		case "POST":
			v := map[string]any{"id": f.id("vpc"), "name": body["name"], "description": body["description"], "region": "dhaka-1",
				"ip_range": "10.10.0.0/20", "status": "active", "is_default": false, "firewall_allow": true, "project_id": "p1"}
			for _, k := range []string{"region", "ip_range", "project_id"} {
				if body[k] != nil {
					v[k] = body[k]
				}
			}
			f.vpcs[v["id"].(string)] = v
			reply(w, 201, f.vpcView(v))
		}
		return
	}
	v, ok := f.vpcs[parts[1]]
	if !ok {
		notFound(w)
		return
	}
	switch r.Method {
	case "GET":
		reply(w, 200, f.vpcView(v))
	case "PATCH":
		for _, k := range []string{"name", "firewall_allow"} {
			if body[k] != nil {
				v[k] = body[k]
			}
		}
		if d, ok := body["description"].(string); ok {
			v["description"] = d
			if d == "" {
				v["description"] = nil
			}
		}
		reply(w, 200, f.vpcView(v))
	case "DELETE":
		if f.vpcView(v)["member_count"].(int) > 0 {
			reply(w, 409, map[string]any{"detail": "Move the servers out first", "code": "conflict"})
			return
		}
		delete(f.vpcs, parts[1])
		reply(w, 200, map[string]any{"message": "VPC deleted"})
	}
}

// volumes: attach / detach / create settle on the next look, like the worker jobs.
func (f *fakeAPI) volumes(w http.ResponseWriter, r *http.Request, parts []string, body map[string]any) {
	if len(parts) == 1 && r.Method == "POST" {
		v := map[string]any{"id": f.id("vol"), "name": body["name"], "size": body["size"], "status": "pending",
			"region": "dhaka-1", "mc2_instance_id": body["mc2_instance_id"]}
		if id, ok := body["mc2_instance_id"].(string); ok {
			v["region"] = f.servers[id]["region"]
		} else if body["region"] != nil {
			v["region"] = body["region"]
		}
		f.vols[v["id"].(string)] = v
		reply(w, 201, v)
		return
	}
	if len(parts) == 1 {
		out := []map[string]any{}
		for _, v := range f.vols {
			out = append(out, v)
		}
		reply(w, 200, out)
		return
	}
	v, ok := f.vols[parts[1]]
	if !ok {
		notFound(w)
		return
	}
	if len(parts) == 3 {
		if parts[2] == "attach" {
			v["status"], v["mc2_instance_id"] = "attaching", body["resource_id"]
		} else {
			v["status"] = "detaching"
		}
		reply(w, 200, map[string]any{"message": "started"})
		return
	}
	switch r.Method {
	case "GET":
		switch v["status"] {
		case "pending", "attaching":
			v["status"] = "available"
			if v["mc2_instance_id"] != nil {
				v["status"], v["device"] = "bound", "/dev/disk/by-id/scsi-0QEMU_"+parts[1]
			}
		case "detaching":
			v["status"], v["mc2_instance_id"], v["device"] = "available", nil, nil
		case "deleting":
			delete(f.vols, parts[1])
			notFound(w)
			return
		}
		reply(w, 200, v)
	case "DELETE":
		if v["mc2_instance_id"] != nil {
			reply(w, 409, map[string]any{"detail": "Detach the volume first", "code": "conflict"})
			return
		}
		v["status"] = "deleting"
		reply(w, 200, map[string]any{"message": "PVC deletion started"})
	}
}

func (f *fakeAPI) databases(w http.ResponseWriter, r *http.Request, parts []string, body map[string]any) {
	if len(parts) == 1 {
		d := map[string]any{"id": f.id("db"), "name": body["name"], "engine": body["engine"], "version": "8.4", "size": body["size"],
			"plan": body["plan"], "read_nodes": 0, "region": "dhaka-1", "status": "creating", "endpoint": "10.0.0.9", "port": 3306,
			"database_name": "app", "username": "app", "project_id": "p1", "tags": []any{}, "trusted_sources": body["trusted_sources"]}
		if d["trusted_sources"] == nil {
			d["trusted_sources"] = []any{}
		}
		f.dbs[d["id"].(string)] = d
		reply(w, 201, d)
		return
	}
	d, ok := f.dbs[parts[1]]
	if !ok {
		notFound(w)
		return
	}
	if len(parts) >= 3 {
		switch parts[2] {
		case "credentials":
			reply(w, 200, map[string]any{"host": "10.0.0.9", "port": 3306, "username": "app", "password": "pw-" + parts[1], "uri": "mysql://app:pw@10.0.0.9:3306/app"})
		case "settings":
			for k, v := range body {
				d[k] = v
			}
			reply(w, 200, d)
		case "users":
			switch {
			case r.Method == "GET":
				out := []map[string]any{}
				for k, u := range f.dbUsers {
					if strings.HasPrefix(k, parts[1]+"/") {
						out = append(out, u)
					}
				}
				reply(w, 200, map[string]any{"users": out})
			case r.Method == "POST":
				access := body["access"]
				f.dbUsers[parts[1]+"/"+body["username"].(string)] = map[string]any{"username": body["username"], "host": "%", "access": access}
				reply(w, 200, map[string]any{"username": body["username"], "password": "generated"})
			default:
				delete(f.dbUsers, parts[1]+"/"+parts[3])
				reply(w, 200, map[string]any{"message": "deleted"})
			}
		}
		return
	}
	switch r.Method {
	case "GET":
		switch d["status"] {
		case "creating", "updating":
			d["status"] = "available"
		case "deleting":
			delete(f.dbs, parts[1])
			notFound(w)
			return
		}
		reply(w, 200, d)
	case "PATCH":
		for k, v := range body {
			d[k] = v
		}
		d["status"] = "updating"
		reply(w, 200, d)
	case "DELETE":
		d["status"] = "deleting"
		reply(w, 200, map[string]any{"message": "deleting"})
	}
}

func (f *fakeAPI) bucketAPI(w http.ResponseWriter, r *http.Request, parts []string, body map[string]any) {
	if len(parts) == 1 {
		b := map[string]any{"id": f.id("bkt"), "name": body["name"], "region": "dhaka-1", "status": "active", "project_id": "p1",
			"public_access": body["public_access"] == true, "endpoint": "https://s3.example.com/" + body["name"].(string)}
		f.buckets[b["id"].(string)] = b
		reply(w, 201, b)
		return
	}
	b, ok := f.buckets[parts[1]]
	if !ok {
		notFound(w)
		return
	}
	switch {
	case len(parts) == 3:
		b["public_access"] = body["public_access"]
		reply(w, 200, map[string]any{"message": "ok"})
	case r.Method == "GET":
		reply(w, 200, b)
	case r.Method == "DELETE":
		delete(f.buckets, parts[1])
		reply(w, 200, map[string]any{"message": "deleted"})
	}
}

func (f *fakeAPI) registryAPI(w http.ResponseWriter, r *http.Request, parts []string, body map[string]any) {
	if len(parts) == 1 {
		g := map[string]any{"id": f.id("reg"), "name": body["name"], "region": "dhaka-1", "status": "creating", "project_id": "p1",
			"endpoint": "Creating..."}
		f.regs[g["id"].(string)] = g
		reply(w, 201, g)
		return
	}
	g, ok := f.regs[parts[1]]
	if !ok {
		notFound(w)
		return
	}
	switch r.Method {
	case "GET":
		g["status"], g["endpoint"] = "active", "registry.example.com/"+g["name"].(string)
		reply(w, 200, g)
	case "DELETE":
		delete(f.regs, parts[1])
		reply(w, 200, map[string]any{"message": "deleted"})
	}
}

func (f *fakeAPI) projectAPI(w http.ResponseWriter, r *http.Request, parts []string, body map[string]any) {
	if len(parts) == 1 {
		if r.Method == "GET" {
			out := []map[string]any{}
			for _, p := range f.projects {
				out = append(out, p)
			}
			reply(w, 200, out)
			return
		}
		p := map[string]any{"id": f.id("prj"), "name": body["name"], "description": body["description"], "is_default": false}
		f.projects[p["id"].(string)] = p
		reply(w, 201, p)
		return
	}
	p, ok := f.projects[parts[1]]
	if !ok {
		notFound(w)
		return
	}
	switch {
	case len(parts) == 3 && parts[2] == "set-default":
		for _, o := range f.projects {
			o["is_default"] = false
		}
		p["is_default"] = true
		reply(w, 200, p)
	case r.Method == "GET":
		reply(w, 200, p)
	case p["is_default"] == true:
		reply(w, 400, map[string]any{"detail": "Cannot change the default project", "code": "bad_request"})
	case r.Method == "PATCH":
		for k, v := range body {
			p[k] = v
		}
		reply(w, 200, p)
	case r.Method == "DELETE":
		delete(f.projects, parts[1])
		reply(w, 200, map[string]any{"message": "Project deleted successfully"})
	}
}

func (f *fakeAPI) apiKeyAPI(w http.ResponseWriter, r *http.Request, parts []string, body map[string]any) {
	switch {
	case len(parts) == 0 && r.Method == "GET":
		out := []map[string]any{}
		for _, k := range f.apikeys {
			out = append(out, k)
		}
		reply(w, 200, out)
	case len(parts) == 0:
		id := f.id("apikey")
		k := map[string]any{"id": id, "name": body["name"], "role": body["role"], "key_prefix": "cxk_" + id[len(id)-4:], "expires_at": nil}
		if d, _ := body["expires_in_days"].(float64); d > 0 {
			k["expires_at"] = "2027-03-02T00:00:00+00:00"
		}
		f.apikeys[id] = k
		out := map[string]any{"key": "cxk_secret_" + id}
		for kk, v := range k {
			out[kk] = v
		}
		reply(w, 201, out)
	case r.Method == "DELETE":
		if _, ok := f.apikeys[parts[0]]; !ok {
			notFound(w)
			return
		}
		delete(f.apikeys, parts[0])
		reply(w, 200, map[string]any{"message": "API key deleted"})
	default:
		notFound(w)
	}
}
