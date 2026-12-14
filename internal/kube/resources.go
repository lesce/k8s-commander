package kube

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"
)

// APIResource mirrors one entry of `kubectl api-resources`.
type APIResource struct {
	Name       string   `json:"name"`
	Namespaced bool     `json:"namespaced"`
	Kind       string   `json:"kind"`
	ShortNames []string `json:"shortNames"`
}

// APIResources returns the server's resource catalog for the selected
// context. It parses the DEFAULT table output of `kubectl api-resources`:
// `-o json` is not portable — kubectl 1.36+ rejects it with
// "--output json is not available", while the table format (NAME
// SHORTNAMES APIVERSION NAMESPACED KIND) is stable across versions.
// Parsing is header-driven, so older variants (APIGROUP) and extra
// columns still work.
func (c *Client) APIResources() ([]APIResource, error) {
	out, err := c.run(false, "api-resources")
	if err != nil {
		return nil, fmt.Errorf("api-resources: %s", err)
	}
	res, perr := parseAPIResourcesTable(out)
	if perr != nil {
		return nil, fmt.Errorf("api-resources: %w", perr)
	}
	sort.Slice(res, func(i, j int) bool { return res[i].Name < res[j].Name })
	return res, nil
}

func parseAPIResourcesTable(out string) ([]APIResource, error) {
	var header []string
	var res []APIResource
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		if header == nil {
			if fields[0] == "NAME" {
				header = fields
			}
			continue
		}
		switch {
		case len(fields) == len(header):
			// complete row
		case len(fields) == len(header)-1:
			// row without the optional SHORTNAMES column
			idx := column(header, "SHORTNAMES")
			if idx < 0 {
				continue
			}
			fields = append(fields[:idx], append([]string{""}, fields[idx:]...)...)
		default:
			continue // not a data row
		}
		r := APIResource{
			Name:       cell(header, fields, "NAME"),
			Kind:       cell(header, fields, "KIND"),
			Namespaced: strings.EqualFold(cell(header, fields, "NAMESPACED"), "true"),
		}
		if sn := cell(header, fields, "SHORTNAMES"); sn != "" {
			r.ShortNames = strings.Split(sn, ",")
		}
		if r.Name != "" && r.Kind != "" {
			res = append(res, r)
		}
	}
	if len(res) == 0 {
		return nil, fmt.Errorf("no resources parsed from table output")
	}
	return res, nil
}

func column(header []string, name string) int {
	for i, h := range header {
		if h == name {
			return i
		}
	}
	return -1
}

func cell(header, fields []string, name string) string {
	i := column(header, name)
	if i < 0 || i >= len(fields) {
		return ""
	}
	return fields[i]
}

// clusterScopedFallback is used by GuessResource when the server
// catalog is unavailable (api-resources failed): these well-known
// types are cluster-scoped, everything else is assumed namespaced.
var clusterScopedFallback = map[string]bool{
	"nodes": true, "namespaces": true, "persistentvolumes": true,
	"storageclasses": true, "clusterroles": true, "clusterrolebindings": true,
	"customresourcedefinitions": true, "apiservices": true, "ingressclasses": true,
	"csidrivers": true, "csinodes": true, "runtimeclasses": true,
	"componentstatuses": true, "volumeattachments": true,
}

// GuessResource builds a best-effort resource descriptor from a
// plural name without the server catalog. kubectl validates the type
// server-side, so unknown names still surface a clear error.
func GuessResource(name string) APIResource {
	name = strings.ToLower(strings.TrimSpace(name))
	kind := name
	if kind != "" {
		kind = strings.ToUpper(name[:1]) + name[1:]
	}
	return APIResource{
		Name:       name,
		Namespaced: !clusterScopedFallback[name],
		Kind:       kind,
	}
}

// FindResource resolves user input (plural, singular, shortname or kind,
// case-insensitive) to the matching catalog entry.
func FindResource(catalog []APIResource, input string) (APIResource, bool) {
	in := strings.ToLower(strings.TrimSpace(input))
	for _, r := range catalog {
		if strings.EqualFold(r.Name, in) || strings.EqualFold(r.Kind, in) {
			return r, true
		}
	}
	for _, r := range catalog {
		for _, s := range r.ShortNames {
			if strings.EqualFold(s, in) {
				return r, true
			}
		}
	}
	return APIResource{}, false
}

// Column describes one table column.
type Column struct {
	Title string
	Width int
}

// Row is one object rendered into table cells. Name is kept separately
// because actions (describe, logs) operate on it.
type Row struct {
	Name      string
	Namespace string
	Cells     []string
	Labels    map[string]string
}

// Listing is a fully rendered resource listing.
type Listing struct {
	Resource APIResource
	Columns  []Column
	Rows     []Row
}

type objectList struct {
	Items []map[string]any `json:"items"`
}

// List fetches resourceType and renders it through the column spec.
func (c *Client) List(resource APIResource) (*Listing, error) {
	out, err := c.run(resource.Namespaced, "get", resource.Name, "-o", "json")
	if err != nil {
		return nil, fmt.Errorf("get %s: %s", resource.Name, err)
	}
	var list objectList
	if err := json.Unmarshal([]byte(out), &list); err != nil {
		return nil, fmt.Errorf("parse %s list: %w", resource.Name, err)
	}
	spec := specFor(resource.Name)
	l := &Listing{
		Resource: resource,
		Columns:  spec.columns,
		Rows:     make([]Row, 0, len(list.Items)),
	}
	for _, item := range list.Items {
		cells := spec.extract(item)
		row := Row{
			Name:      str(item, "metadata", "name"),
			Namespace: str(item, "metadata", "namespace"),
			Cells:     cells,
			Labels:    labels(item),
		}
		if row.Name == "" && len(cells) > 0 {
			row.Name = cells[0]
		}
		l.Rows = append(l.Rows, row)
	}
	sort.Slice(l.Rows, func(i, j int) bool { return l.Rows[i].Name < l.Rows[j].Name })
	return l, nil
}

func labels(obj map[string]any) map[string]string {
	m := anymap(obj, "metadata", "labels")
	out := make(map[string]string, len(m))
	for k, v := range m {
		if s, ok := v.(string); ok {
			out[k] = s
		}
	}
	return out
}

type columnSpec struct {
	columns []Column
	extract func(obj map[string]any) []string
}

// genericSpec renders just NAME/AGE for any resource we don't know,
// including CRDs.
func genericSpec() columnSpec {
	return columnSpec{
		columns: []Column{{"NAME", 40}, {"AGE", 10}},
		extract: func(obj map[string]any) []string {
			return []string{str(obj, "metadata", "name"), age(obj)}
		},
	}
}

func specFor(name string) columnSpec {
	switch strings.ToLower(name) {
	case "pods":
		return columnSpec{
			columns: []Column{{"NAME", 32}, {"READY", 9}, {"STATUS", 18}, {"RESTARTS", 9}, {"AGE", 10}, {"NODE", 22}, {"IP", 16}},
			extract: func(obj map[string]any) []string {
				return []string{
					str(obj, "metadata", "name"),
					podReady(obj),
					podStatus(obj),
					podRestarts(obj),
					age(obj),
					str(obj, "spec", "nodeName"),
					str(obj, "status", "podIP"),
				}
			},
		}
	case "deployments":
		return columnSpec{
			columns: []Column{{"NAME", 40}, {"READY", 12}, {"UP-TO-DATE", 11}, {"AVAILABLE", 10}, {"AGE", 10}},
			extract: func(obj map[string]any) []string {
				return []string{
					str(obj, "metadata", "name"),
					fmt.Sprintf("%d/%d", num(obj, "status", "readyReplicas"), num(obj, "spec", "replicas")),
					fmt.Sprintf("%d", num(obj, "status", "updatedReplicas")),
					fmt.Sprintf("%d", num(obj, "status", "availableReplicas")),
					age(obj),
				}
			},
		}
	case "statefulsets":
		return columnSpec{
			columns: []Column{{"NAME", 40}, {"READY", 12}, {"AGE", 10}},
			extract: func(obj map[string]any) []string {
				return []string{
					str(obj, "metadata", "name"),
					fmt.Sprintf("%d/%d", num(obj, "status", "readyReplicas"), num(obj, "spec", "replicas")),
					age(obj),
				}
			},
		}
	case "services":
		return columnSpec{
			columns: []Column{{"NAME", 32}, {"TYPE", 12}, {"CLUSTER-IP", 18}, {"PORT(S)", 22}, {"AGE", 10}},
			extract: func(obj map[string]any) []string {
				return []string{
					str(obj, "metadata", "name"),
					str(obj, "spec", "type"),
					str(obj, "spec", "clusterIP"),
					servicePorts(obj),
					age(obj),
				}
			},
		}
	case "nodes":
		return columnSpec{
			columns: []Column{{"NAME", 28}, {"STATUS", 22}, {"ROLES", 20}, {"AGE", 10}, {"VERSION", 12}},
			extract: func(obj map[string]any) []string {
				return []string{
					str(obj, "metadata", "name"),
					nodeStatus(obj),
					nodeRoles(obj),
					age(obj),
					str(obj, "status", "nodeInfo", "kubeletVersion"),
				}
			},
		}
	case "namespaces":
		return columnSpec{
			columns: []Column{{"NAME", 40}, {"STATUS", 12}, {"AGE", 10}},
			extract: func(obj map[string]any) []string {
				return []string{
					str(obj, "metadata", "name"),
					str(obj, "status", "phase"),
					age(obj),
				}
			},
		}
	case "events":
		return columnSpec{
			columns: []Column{{"LAST SEEN", 12}, {"TYPE", 10}, {"REASON", 24}, {"OBJECT", 36}, {"MESSAGE", 60}},
			extract: func(obj map[string]any) []string {
				inv := str(obj, "involvedObject", "kind") + "/" + str(obj, "involvedObject", "name")
				return []string{
					eventAge(obj),
					str(obj, "type"),
					str(obj, "reason"),
					inv,
					truncate(str(obj, "message"), 58),
				}
			},
		}
	case "jobs":
		return columnSpec{
			columns: []Column{{"NAME", 40}, {"COMPLETIONS", 12}, {"DURATION", 12}, {"AGE", 10}},
			extract: func(obj map[string]any) []string {
				return []string{
					str(obj, "metadata", "name"),
					fmt.Sprintf("%d/%d", num(obj, "status", "succeeded"), num(obj, "spec", "completions")),
					jobDuration(obj),
					age(obj),
				}
			},
		}
	default:
		return genericSpec()
	}
}

// ---- field helpers -------------------------------------------------------

func anymap(obj map[string]any, path ...string) map[string]any {
	cur := obj
	for _, p := range path {
		next, ok := cur[p].(map[string]any)
		if !ok {
			return map[string]any{}
		}
		cur = next
	}
	return cur
}

// str walks a dotted path and renders the value as a string.
func str(obj map[string]any, path ...string) string {
	cur := anymap(obj, path[:len(path)-1]...)
	v := cur[path[len(path)-1]]
	switch t := v.(type) {
	case nil:
		return "<none>"
	case string:
		if t == "" {
			return "<none>"
		}
		return t
	case float64:
		return strings.TrimSuffix(fmt.Sprintf("%.0f", t), ".0")
	case bool:
		return fmt.Sprintf("%t", t)
	default:
		return fmt.Sprintf("%v", t)
	}
}

func num(obj map[string]any, path ...string) int {
	cur := anymap(obj, path[:len(path)-1]...)
	f, _ := cur[path[len(path)-1]].(float64)
	return int(f)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n-1] + "…"
}

func creationTime(obj map[string]any) time.Time {
	ts := str(obj, "metadata", "creationTimestamp")
	if ts == "<none>" {
		return time.Time{}
	}
	t, err := time.Parse(time.RFC3339, ts)
	if err != nil {
		return time.Time{}
	}
	return t
}

// age renders a kubectl-style age (e.g. "5m", "3h", "2d5h").
func age(obj map[string]any) string {
	t := creationTime(obj)
	if t.IsZero() {
		return "<unknown>"
	}
	return FormatAge(time.Since(t))
}

// FormatAge renders a duration the way kubectl does.
func FormatAge(d time.Duration) string {
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	case d < 365*24*time.Hour:
		days := int(d.Hours()) / 24
		hours := int(d.Hours()) % 24
		if hours == 0 {
			return fmt.Sprintf("%dd", days)
		}
		return fmt.Sprintf("%dd%dh", days, hours)
	default:
		return fmt.Sprintf("%dy", int(d.Hours()/24/365))
	}
}

func eventAge(obj map[string]any) string {
	for _, field := range []string{"lastTimestamp", "eventTime", "firstTimestamp"} {
		if v, ok := obj[field].(string); ok && v != "" {
			if t, err := time.Parse(time.RFC3339, v); err == nil {
				return FormatAge(time.Since(t))
			}
		}
	}
	return "<unknown>"
}

// sub walks nested object maps, returning nil when the path is missing.
func sub(m map[string]any, keys ...string) map[string]any {
	if m == nil {
		return nil
	}
	cur := m
	for _, k := range keys {
		next, ok := cur[k].(map[string]any)
		if !ok {
			return nil
		}
		cur = next
	}
	return cur
}

func podReady(obj map[string]any) string {
	statuses := containerList(obj, "containerStatuses")
	ready := 0
	for _, s := range statuses {
		if m, _ := s.(map[string]any); m["ready"] == true {
			ready++
		}
	}
	total := len(statuses)
	if total == 0 {
		if spec, _ := obj["spec"].(map[string]any); spec != nil {
			if cs, _ := spec["containers"].([]any); cs != nil {
				total = len(cs)
			}
		}
	}
	return fmt.Sprintf("%d/%d", ready, total)
}

func podStatus(obj map[string]any) string {
	phase := str(obj, "status", "phase")
	// kubectl order: a waiting reason (CrashLoopBackOff, ErrImagePull…)
	// wins over the phase.
	for _, s := range containerList(obj, "containerStatuses") {
		st, _ := s.(map[string]any)
		if wait := sub(st, "state", "waiting"); wait != nil {
			if r, ok := wait["reason"].(string); ok && r != "" && r != "ContainerCreating" && r != "PodInitializing" {
				return r
			}
		}
	}
	switch phase {
	case "Succeeded":
		return "Completed"
	default:
		return phase
	}
}

func podRestarts(obj map[string]any) string {
	n := 0
	for _, key := range []string{"containerStatuses", "initContainerStatuses"} {
		for _, s := range containerList(obj, key) {
			if m, ok := s.(map[string]any)["restartCount"].(float64); ok {
				n += int(m)
			}
		}
	}
	return fmt.Sprintf("%d", n)
}

func containerList(obj map[string]any, key string) []any {
	status, _ := obj["status"].(map[string]any)
	if status == nil {
		return nil
	}
	l, _ := status[key].([]any)
	return l
}

func servicePorts(obj map[string]any) string {
	spec, _ := obj["spec"].(map[string]any)
	ports, _ := spec["ports"].([]any)
	if ports == nil {
		return "<none>"
	}
	parts := make([]string, 0, len(ports))
	for _, p := range ports {
		m, _ := p.(map[string]any)
		port, _ := m["port"].(float64)
		proto, _ := m["protocol"].(string)
		if proto == "" {
			proto = "TCP"
		}
		s := fmt.Sprintf("%d/%s", int(port), proto)
		if np, ok := m["nodePort"].(float64); ok {
			s += fmt.Sprintf(":%d", int(np))
		}
		parts = append(parts, s)
	}
	return strings.Join(parts, ",")
}

func nodeStatus(obj map[string]any) string {
	status, _ := obj["status"].(map[string]any)
	conds, _ := status["conditions"].([]any)
	ready := "Unknown"
	for _, c := range conds {
		m, _ := c.(map[string]any)
		if m["type"] == "Ready" {
			if s, ok := m["status"].(string); ok {
				ready = s
			}
		}
	}
	switch ready {
	case "True":
		if str(obj, "spec", "unschedulable") == "true" {
			return "Ready,SchedulingDisabled"
		}
		return "Ready"
	case "False":
		return "NotReady"
	default:
		return ready
	}
}

func nodeRoles(obj map[string]any) string {
	meta := anymap(obj, "metadata", "labels")
	var roles []string
	for k := range meta {
		switch {
		case strings.HasPrefix(k, "node-role.kubernetes.io/"):
			roles = append(roles, strings.TrimPrefix(k, "node-role.kubernetes.io/"))
		case k == "node.kubernetes.io/control-plane" || k == "node-role.kubernetes.io/control-plane":
			roles = append(roles, "control-plane")
		}
	}
	sort.Strings(roles)
	if len(roles) == 0 {
		return "<none>"
	}
	return strings.Join(roles, ",")
}

func jobDuration(obj map[string]any) string {
	start := str(obj, "status", "startTime")
	if start == "<none>" {
		return "<none>"
	}
	st, err := time.Parse(time.RFC3339, start)
	if err != nil {
		return "<none>"
	}
	end := time.Now()
	if c := str(obj, "status", "completionTime"); c != "<none>" {
		if ct, err := time.Parse(time.RFC3339, c); err == nil {
			end = ct
		}
	}
	return FormatAge(end.Sub(st))
}
