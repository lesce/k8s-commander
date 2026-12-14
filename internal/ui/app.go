package ui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/lesce/k8s-commander/internal/kube"
)

const refreshInterval = 5 * time.Second

var quickResources = []string{"pods", "deployments", "services", "nodes", "events", "namespaces"}

type viewMode int

const (
	viewList viewMode = iota
	viewDescribe
	viewLogs
)

type overlayKind int

const (
	overlayNone overlayKind = iota
	overlayContexts
	overlayNamespaces
	overlayContainers
	overlayHelp
)

type inputKind int

const (
	inputNone inputKind = iota
	inputCommand
	inputFilter
)

// ---- messages ------------------------------------------------------------

type tickMsg time.Time

type clustersMsg struct{ clusters []kube.Cluster }

type apiResMsg struct {
	kc  string
	ctx string
	res []kube.APIResource
	err error
}

type listingMsg struct {
	kc      string
	ctx     string
	ns      string
	resName string
	listing *kube.Listing
	err     error
}

type nsMsg struct {
	kc         string
	ctx        string
	namespaces []string
	err        error
}

type containersMsg struct {
	pod        string
	containers []string
	err        error
}

type describeMsg struct {
	title string
	text  string
	err   error
}

type logsLineMsg string
type logsClosedMsg struct{}

// execDoneMsg is sent when the interactive pod shell exits and the
// terminal is handed back to the TUI.
type execDoneMsg struct{ err error }

// ---- model ---------------------------------------------------------------

// Model is the root bubbletea model for k8s-commander.
type Model struct {
	kube *kube.Client

	width, height int

	mode    viewMode
	overlay overlayKind
	input   inputKind

	// cluster = one kubeconfig file (ka/kb style); switching pins both
	// the file and one of its contexts
	kubeconfig     string // raw --kubeconfig value from startup
	clusters       []kube.Cluster
	clusterPath    string // active cluster's kubeconfig path
	contextsLoaded bool
	contextName    string
	namespaces     []string
	apiRes         []kube.APIResource
	pickerRefs     []clusterRef // maps picker rows to cluster+context

	resource kube.APIResource
	listing  *kube.Listing
	tview    tableView

	filter      string
	filterInput textinput.Model
	cmdInput    textinput.Model

	picker        picker
	pickerPod     string // pod awaiting a container choice
	pickerAction  string // why: "logs" or "exec"
	describe      viewport.Model
	describeTitle string
	logs          linesViewer
	logsTitle     string
	logStream     *kube.LogStream

	status      string
	errMsg      string
	autoRefresh bool
	loading     bool
	overlayH    int
}

// clusterRef maps one picker row to a cluster file and a context in it.
type clusterRef struct {
	cluster kube.Cluster
	ctx     string
	broken  bool // selecting shows the load error instead of switching
}

// New returns the initial model. kubeconfig is the --kubeconfig value
// (empty = kubectl's own default resolution).
func New(kubeconfig string) Model {
	fi := textinput.New()
	fi.Prompt = "/"
	fi.CharLimit = 200

	ci := textinput.New()
	ci.Prompt = ":"
	ci.CharLimit = 100

	return Model{
		kube:        &kube.Client{},
		kubeconfig:  kubeconfig,
		mode:        viewList,
		autoRefresh: true,
		filterInput: fi,
		cmdInput:    ci,
		picker:      newPicker(""),
		// pods is always a safe default, so listings work before
		// api-resources resolves (or even if it fails)
		resource: kube.APIResource{Name: "pods", Namespaced: true, Kind: "Pod"},
	}
}

// Init loads the kubeconfig clusters and starts the refresh ticker.
func (m Model) Init() tea.Cmd {
	return tea.Batch(loadClustersCmd(m.kubeconfig), tickCmd())
}

func tickCmd() tea.Cmd {
	return tea.Tick(refreshInterval, func(t time.Time) tea.Msg { return tickMsg(t) })
}

func loadClustersCmd(kubeconfig string) tea.Cmd {
	return func() tea.Msg {
		return clustersMsg{clusters: kube.Clusters(kubeconfig)}
	}
}

func (m *Model) loadApiResCmd() tea.Cmd {
	c := *m.kube
	return func() tea.Msg {
		res, err := c.APIResources()
		return apiResMsg{kc: c.Kubeconfig, ctx: c.Context, res: res, err: err}
	}
}

func (m *Model) loadListingCmd() tea.Cmd {
	c := *m.kube // snapshot: compare on arrival, drop stale results
	res := m.resource
	return func() tea.Msg {
		l, err := c.List(res)
		return listingMsg{kc: c.Kubeconfig, ctx: c.Context, ns: c.Namespace, resName: res.Name, listing: l, err: err}
	}
}

func (m *Model) loadNamespacesCmd() tea.Cmd {
	c := *m.kube
	return func() tea.Msg {
		ns, err := c.Namespaces()
		return nsMsg{kc: c.Kubeconfig, ctx: c.Context, namespaces: ns, err: err}
	}
}

func (m *Model) describeCmd(kindSpecific bool, resource, name string) tea.Cmd {
	c := *m.kube
	kind := strings.ToLower(m.resource.Kind)
	if kind == "" {
		kind = resource
	}
	title := fmt.Sprintf("describe %s/%s · ctx %s · ns %s", kind, name, displayCtx(c.Context), displayNS(c.Namespace))
	return func() tea.Msg {
		text, err := c.Describe(kindSpecific, resource, name)
		return describeMsg{title: title, text: text, err: err}
	}
}

func (m *Model) containersCmd(pod string) tea.Cmd {
	c := *m.kube
	return func() tea.Msg {
		containers, err := c.PodContainers(pod)
		return containersMsg{pod: pod, containers: containers, err: err}
	}
}

func listenLogs(ch <-chan string) tea.Cmd {
	return func() tea.Msg {
		line, ok := <-ch
		if !ok {
			return logsClosedMsg{}
		}
		return logsLineMsg(line)
	}
}

func displayCtx(ctx string) string {
	if ctx == "" {
		return "(kubeconfig default)"
	}
	return ctx
}

func displayNS(ns string) string {
	if ns == "" {
		return "default"
	}
	return ns
}

// ---- update --------------------------------------------------------------

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.describe.Width = m.width - 4
		m.describe.Height = m.bodyHeight() - 1
		m.logs.resize(m.bodyHeight()-1, m.width-2)
		m.rebuildTable()

	case tickMsg:
		cmd := tickCmd()
		// never fire a listing before a resource and context are known:
		// `kubectl get ""` produces the confusing "resource type """ error
		if m.mode == viewList && m.autoRefresh && !m.loading &&
			m.totalContexts() > 0 && m.resource.Name != "" {
			m.loading = true
			return m, tea.Batch(cmd, m.loadListingCmd())
		}
		return m, cmd

	case clustersMsg:
		m.clusters = msg.clusters
		m.contextsLoaded = true
		if m.contextName == "" {
			// pick the first cluster that has contexts; within it the
			// file's current-context, else its first context
			for _, cl := range m.clusters {
				if len(cl.Contexts) == 0 {
					continue
				}
				ctx := cl.Current
				if ctx == "" {
					ctx = cl.Contexts[0].Name
				}
				return m, m.applyCluster(cl, ctx, true)
			}
			// no usable contexts anywhere; the empty-state body explains
			m.errMsg = ""
		}
		return m, nil

	case apiResMsg:
		if msg.kc != m.kube.Kubeconfig || msg.ctx != m.kube.Context {
			return m, nil // stale
		}
		if msg.err != nil {
			// keep the hardcoded resource; the listing from applyContext
			// is already in flight and will surface real errors
			m.errMsg = "api-resources: " + msg.err.Error() +
				" — shortname lookups (:po) disabled"
			return m, nil
		}
		m.apiRes = msg.res
		// keep the current resource if the new cluster still has it,
		// otherwise fall back to pods
		prev := m.resource.Name
		if found, ok := kube.FindResource(m.apiRes, prev); ok {
			m.resource = found
		} else {
			m.setResourceByName("pods")
		}
		if m.resource.Name != prev {
			// only reload when the resource actually changed
			m.loading = true
			return m, m.loadListingCmd()
		}
		return m, nil

	case nsMsg:
		if msg.kc != m.kube.Kubeconfig || msg.ctx != m.kube.Context {
			return m, nil
		}
		if msg.err != nil {
			m.namespaces = nil
			return m, nil // surfaced by listing errors too
		}
		m.namespaces = msg.namespaces

	case listingMsg:
		if msg.kc != m.kube.Kubeconfig || msg.ctx != m.kube.Context ||
			msg.ns != m.kube.Namespace || msg.resName != m.resource.Name {
			return m, nil // stale
		}
		m.loading = false
		if msg.err != nil {
			m.errMsg = msg.err.Error()
			return m, nil
		}
		m.errMsg = ""
		m.applyListing(msg.listing)
		return m, nil

	case containersMsg:
		if msg.err != nil {
			m.errMsg = msg.err.Error()
			m.pickerAction = ""
			return m, nil
		}
		if len(msg.containers) <= 1 {
			pod := msg.pod
			action := m.pickerAction
			m.pickerAction = ""
			if action == "exec" {
				container := ""
				if len(msg.containers) > 0 {
					container = msg.containers[0]
				}
				return m, m.startExec(pod, container)
			}
			return m, m.startLogs(pod, "")
		}
		return m.openContainerPicker(msg.pod, msg.containers, m.pickerAction)

	case describeMsg:
		if msg.err != nil {
			m.errMsg = msg.err.Error()
			return m, nil
		}
		m.mode = viewDescribe
		m.describeTitle = msg.title
		m.describe = viewport.New(m.width-4, m.bodyHeight()-1)
		m.describe.SetContent(wrapText(msg.text, m.width-6))
		m.describe.GotoTop()
		return m, nil

	case logsLineMsg:
		if m.logStream == nil {
			return m, nil // stream already stopped
		}
		m.logs.append(string(msg))
		return m, listenLogs(m.logStream.Lines())

	case logsClosedMsg:
		if m.logStream != nil {
			m.logStream = nil
			m.status = "log stream ended"
		}
		return m, nil

	case execDoneMsg:
		// the pod may have changed while you were in the shell
		m.loading = true
		if msg.err != nil {
			m.errMsg = "exec: " + msg.err.Error()
			m.status = ""
		} else {
			m.errMsg = ""
			m.status = "shell session ended"
		}
		return m, m.loadListingCmd()

	case tea.KeyMsg:
		return m.handleKey(msg)
	}
	return m, nil
}

func (m Model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	key := msg.String()

	// quit works everywhere except while typing
	if key == "ctrl+c" {
		return m, tea.Quit
	}

	// overlays capture all keys
	if m.overlay != overlayNone {
		return m.handleOverlayKey(msg)
	}

	// text inputs capture all keys
	switch m.input {
	case inputCommand:
		var cmd tea.Cmd
		m.cmdInput, cmd = m.cmdInput.Update(msg)
		switch key {
		case "esc":
			m.input = inputNone
			return m, nil
		case "enter":
			val := strings.TrimSpace(m.cmdInput.Value())
			m.cmdInput.SetValue("")
			m.input = inputNone
			if val == "" {
				return m, nil
			}
			return m.applyCommand(val)
		}
		return m, cmd
	case inputFilter:
		var cmd tea.Cmd
		m.filterInput, cmd = m.filterInput.Update(msg)
		m.filter = m.filterInput.Value()
		m.applyFilter()
		switch key {
		case "esc":
			m.filter = ""
			m.filterInput.SetValue("")
			m.input = inputNone
			m.applyFilter()
			return m, nil
		case "enter":
			m.input = inputNone
			return m, nil
		}
		return m, cmd
	}

	switch m.mode {
	case viewList:
		return m.handleListKey(msg)
	case viewDescribe:
		return m.handleDescribeKey(msg)
	case viewLogs:
		return m.handleLogsKey(msg)
	}
	return m, nil
}

func (m Model) handleListKey(msg tea.Msg) (tea.Model, tea.Cmd) {
	key := msg.(tea.KeyMsg).String()
	switch key {
	case "q":
		return m, tea.Quit
	case "c":
		return m.openContexts()
	case "n":
		return m.openNamespaces()
	case "?":
		return m.openHelp()
	case ":":
		m.input = inputCommand
		return m, m.cmdInput.Focus()
	case "/":
		m.input = inputFilter
		return m, m.filterInput.Focus()
	case "r":
		if m.loading {
			return m, nil
		}
		m.loading = true
		return m, m.loadListingCmd()
	case "a":
		m.autoRefresh = !m.autoRefresh
		if m.autoRefresh {
			m.status = "auto-refresh on"
		} else {
			m.status = "auto-refresh paused"
		}
		return m, nil
	case "l":
		return m.logsForSelected()
	case "s":
		return m.shellForSelected()
	case "enter":
		return m.describeSelected()
	case "1", "2", "3", "4", "5", "6":
		idx := int(key[0] - '1')
		if idx < len(quickResources) {
			m.setResourceByName(quickResources[idx])
			m.loading = true
			return m, m.loadListingCmd()
		}

	case "up", "k":
		m.tview.up(1)
		return m, nil
	case "down", "j":
		m.tview.down(1)
		return m, nil
	case "b", "pgup":
		m.tview.pageUp()
		return m, nil
	case "f", "pgdown", " ":
		m.tview.pageDown()
		return m, nil
	case "u", "ctrl+u":
		m.tview.halfUp()
		return m, nil
	case "d", "ctrl+d":
		m.tview.halfDown()
		return m, nil
	case "g", "home":
		m.tview.top()
		return m, nil
	case "G", "end":
		m.tview.bottom()
		return m, nil
	}
	return m, nil
}

func (m Model) handleDescribeKey(msg tea.Msg) (tea.Model, tea.Cmd) {
	key := msg.(tea.KeyMsg).String()
	switch key {
	case "esc", "q":
		m.mode = viewList
		return m, nil
	case "g":
		m.describe.GotoTop()
		return m, nil
	case "G":
		m.describe.GotoBottom()
		return m, nil
	}
	var cmd tea.Cmd
	m.describe, cmd = m.describe.Update(msg)
	return m, cmd
}

func (m Model) handleLogsKey(msg tea.Msg) (tea.Model, tea.Cmd) {
	key := msg.(tea.KeyMsg).String()
	switch key {
	case "esc", "q":
		if m.logStream != nil {
			m.logStream.Stop()
			m.logStream = nil
		}
		m.mode = viewList
		return m, nil
	case "g":
		m.logs.top()
		return m, nil
	case "G":
		m.logs.gotoBottom()
		return m, nil
	case "up", "k":
		m.logs.up(1)
		return m, nil
	case "down", "j":
		m.logs.down(1)
		return m, nil
	case "pgup", "b":
		m.logs.up(m.logs.height)
		return m, nil
	case "pgdown", "f", " ":
		m.logs.down(m.logs.height)
		return m, nil
	}
	return m, nil
}

// totalContexts counts contexts across all clusters.
func (m *Model) totalContexts() int {
	n := 0
	for _, cl := range m.clusters {
		n += len(cl.Contexts)
	}
	return n
}

// ---- actions -------------------------------------------------------------

// applyCluster pins both the kubeconfig file and one of its contexts.
// Pinning the file is what makes switching between clusters work even
// when their kubeconfigs reuse context names: kubectl's merged view
// resolves a duplicated --context to the first file only.
func (m *Model) applyCluster(cl kube.Cluster, ctxName string, initial bool) tea.Cmd {
	var ctxDef string
	for _, c := range cl.Contexts {
		if c.Name == ctxName {
			ctxDef = c.Namespace
		}
	}
	m.clusterPath = cl.Path
	m.contextName = ctxName
	m.kube.Kubeconfig = cl.Path
	m.kube.Context = ctxName
	m.kube.Namespace = ctxDef
	if m.kube.Namespace == "" {
		m.kube.Namespace = "default"
	}
	m.namespaces = nil
	m.errMsg = ""
	if cl.Name != "" {
		m.status = "cluster: " + cl.Name + " · context: " + ctxName
	} else {
		m.status = "context: " + ctxName
	}
	if !initial {
		m.rebuildTable() // clear old cluster's rows
	}
	// load the current resource right away (it defaults to pods) instead
	// of waiting for api-resources, which may be slow or fail outright
	m.loading = true
	return tea.Batch(m.loadApiResCmd(), m.loadNamespacesCmd(), m.loadListingCmd())
}

func (m *Model) setResourceByName(name string) {
	res := kube.GuessResource(name)
	if found, ok := kube.FindResource(m.apiRes, name); ok {
		res = found
	}
	m.resource = res
}

func (m Model) applyCommand(val string) (tea.Model, tea.Cmd) {
	switch strings.ToLower(val) {
	case "ctx", "contexts", "context":
		return m.openContexts()
	case "ns", "namespaces":
		return m.openNamespaces()
	case "q", "quit":
		return m, tea.Quit
	}
	if res, ok := kube.FindResource(m.apiRes, val); ok {
		m.resource = res
	} else if len(m.apiRes) > 0 {
		m.errMsg = fmt.Sprintf("unknown resource type %q — try :pods or press ? for help", val)
		return m, nil
	} else {
		// no catalog (api-resources failed): accept the literal plural;
		// kubectl rejects unknown types server-side with a clear error
		m.resource = kube.GuessResource(val)
	}
	m.errMsg = ""
	m.loading = true
	return m, m.loadListingCmd()
}

// openContexts lists every cluster (kubeconfig file) and every context
// in it. When more than one cluster is configured, the sub label shows
// which file a context belongs to; picking an entry pins both.
func (m Model) openContexts() (tea.Model, tea.Cmd) {
	multi := 0
	for _, cl := range m.clusters {
		if len(cl.Contexts) > 0 {
			multi++
		}
	}

	items := make([]pickerItem, 0)
	refs := make([]clusterRef, 0)
	for _, cl := range m.clusters {
		if cl.Err != nil {
			items = append(items, pickerItem{
				label: cl.Name,
				sub:   "✗ " + truncateLine(cl.Err.Error(), 40),
			})
			refs = append(refs, clusterRef{cluster: cl, broken: true})
			continue
		}
		for _, c := range cl.Contexts {
			sub := c.Cluster + " · " + c.AuthInfo
			if multi > 1 {
				sub = cl.Name + " · " + sub
			}
			items = append(items, pickerItem{
				label: c.Name,
				sub:   sub,
				mark:  cl.Path == m.clusterPath && c.Name == m.contextName,
			})
			refs = append(refs, clusterRef{cluster: cl, ctx: c.Name})
		}
	}
	m.pickerRefs = refs

	p := newPicker("clusters · contexts")
	p.setItems(items)
	m.picker = p
	m.overlay = overlayContexts
	m.overlayH = p.lineCount()
	m.rebuildTable()
	return m, nil
}

func (m Model) openNamespaces() (tea.Model, tea.Cmd) {
	items := []pickerItem{{label: "(all namespaces)", sub: ""}}
	cur := m.kube.Namespace
	if cur != "all" {
		items = append(items, pickerItem{label: cur, sub: "", mark: true})
	}
	for _, ns := range m.namespaces {
		if ns == cur {
			continue
		}
		items = append(items, pickerItem{label: ns, sub: ""})
	}
	p := newPicker("namespaces")
	p.setItems(items)
	m.picker = p
	m.overlay = overlayNamespaces
	m.overlayH = p.lineCount()
	m.rebuildTable()
	return m, nil
}

// openContainerPicker asks which container to use. Logs additionally
// offer "(all containers)"; exec needs exactly one, so it does not.
func (m Model) openContainerPicker(pod string, containers []string, action string) (tea.Model, tea.Cmd) {
	items := make([]pickerItem, 0, len(containers)+1)
	if action == "logs" {
		items = append(items, pickerItem{label: "(all containers)", sub: pod})
	}
	for _, c := range containers {
		items = append(items, pickerItem{label: c, sub: pod})
	}
	p := newPicker("containers · " + pod)
	p.setItems(items)
	m.picker = p
	m.pickerPod = pod
	m.pickerAction = action
	m.overlay = overlayContainers
	m.overlayH = p.lineCount()
	m.rebuildTable()
	return m, nil
}

func (m Model) openHelp() (tea.Model, tea.Cmd) {
	m.overlay = overlayHelp
	// the box adds a top and bottom border line to the text
	m.overlayH = len(strings.Split(helpText, "\n")) + 2
	m.rebuildTable()
	return m, nil
}

func (m Model) handleOverlayKey(msg tea.Msg) (tea.Model, tea.Cmd) {
	key := msg.(tea.KeyMsg).String()

	if m.overlay == overlayHelp {
		switch key {
		case "esc", "?", "q", "enter", " ":
			m.overlay = overlayNone
			m.overlayH = 0
			m.rebuildTable()
		}
		return m, nil
	}

	action, idx := m.picker.update(msg)
	switch action {
	case pickerCancel:
		m.overlay = overlayNone
		m.overlayH = 0
		m.pickerPod = ""
		m.pickerAction = ""
		m.rebuildTable()
		return m, nil
	case pickerSelect:
		kind := m.overlay
		m.overlay = overlayNone
		m.overlayH = 0
		m.rebuildTable()
		switch kind {
		case overlayContexts:
			if idx >= 0 && idx < len(m.pickerRefs) {
				ref := m.pickerRefs[idx]
				if ref.broken {
					m.status = "cluster " + ref.cluster.Name + " unavailable: " + ref.cluster.Err.Error()
					return m, nil
				}
				return m, m.applyCluster(ref.cluster, ref.ctx, false)
			}
		case overlayNamespaces:
			if idx == 0 {
				m.kube.Namespace = "all"
			} else if idx > 0 {
				m.kube.Namespace = m.picker.items[idx].label
			}
			m.status = "namespace: " + m.kube.Namespace
			m.pickerPod = ""
			m.loading = true
			return m, m.loadListingCmd()
		case overlayContainers:
			pod := m.pickerPod
			action := m.pickerAction
			m.pickerPod = ""
			m.pickerAction = ""
			container := m.picker.items[idx].label
			if action == "logs" && idx == 0 {
				container = "" // (all containers)
			}
			if action == "exec" {
				return m, m.startExec(pod, container)
			}
			return m, m.startLogs(pod, container)
		}
	}
	return m, nil
}

func (m Model) selectedRow() (kube.Row, bool) {
	if m.listing == nil {
		return kube.Row{}, false
	}
	rows := m.filteredRows()
	i := m.tview.cursor
	if i < 0 || i >= len(rows) {
		return kube.Row{}, false
	}
	return rows[i], true
}

func (m Model) describeSelected() (tea.Model, tea.Cmd) {
	row, ok := m.selectedRow()
	if !ok {
		return m, nil
	}
	if m.resource.Name == "events" {
		// describe is not supported for events; show the message inline
		m.mode = viewDescribe
		m.describeTitle = fmt.Sprintf("event %s · ctx %s · ns %s", row.Name, displayCtx(m.kube.Context), displayNS(m.kube.Namespace))
		var b strings.Builder
		for i, c := range m.listing.Columns {
			b.WriteString(fmt.Sprintf("%-12s %s\n", c.Title, row.Cells[i]))
		}
		m.describe = viewport.New(m.width-4, m.bodyHeight()-1)
		m.describe.SetContent(wrapText(b.String(), m.width-6))
		m.describe.GotoTop()
		return m, nil
	}
	return m, m.describeCmd(m.resource.Namespaced, m.resource.Name, row.Name)
}

func (m Model) logsForSelected() (tea.Model, tea.Cmd) {
	if m.resource.Name != "pods" {
		m.status = "logs are available on the pods view (press 1)"
		return m, nil
	}
	row, ok := m.selectedRow()
	if !ok {
		return m, nil
	}
	m.pickerAction = "logs"
	return m, m.containersCmd(row.Name)
}

// shellForSelected opens an interactive shell (kubectl exec -it) in
// the selected pod; multi-container pods get a container picker first.
func (m Model) shellForSelected() (tea.Model, tea.Cmd) {
	if m.resource.Name != "pods" {
		m.status = "a shell is available on the pods view (press 1)"
		return m, nil
	}
	row, ok := m.selectedRow()
	if !ok {
		return m, nil
	}
	m.pickerAction = "exec"
	return m, m.containersCmd(row.Name)
}

func (m *Model) startLogs(pod, container string) tea.Cmd {
	c := *m.kube
	stream, err := c.StartLogStream(pod, container)
	if err != nil {
		// surface on next update
		m.status = ""
		m.errMsg = err.Error()
		return nil
	}
	if m.logStream != nil {
		m.logStream.Stop()
	}
	m.logStream = stream
	m.logs = newLinesViewer(m.bodyHeight()-1, m.width-2)
	if container == "" {
		m.logsTitle = fmt.Sprintf("logs %s · all containers · ctx %s · ns %s", pod, displayCtx(c.Context), displayNS(c.Namespace))
	} else {
		m.logsTitle = fmt.Sprintf("logs %s · container %s · ctx %s · ns %s", pod, container, displayCtx(c.Context), displayNS(c.Namespace))
	}
	m.mode = viewLogs
	m.errMsg = ""
	m.status = ""
	return listenLogs(stream.Lines())
}

// startExec suspends the TUI and hands the terminal to
// `kubectl exec -it`; the UI resumes when the shell exits.
func (m *Model) startExec(pod, container string) tea.Cmd {
	c := *m.kube
	cmd := c.ExecShellCmd(pod, container)
	m.errMsg = ""
	m.status = ""
	return tea.ExecProcess(cmd, func(err error) tea.Msg {
		return execDoneMsg{err: err}
	})
}

// ---- listing / table ------------------------------------------------------

// applyListing swaps in a fresh listing; the table view keeps its cursor.
func (m *Model) applyListing(l *kube.Listing) {
	m.listing = l
	m.rebuildTable()
}

func (m *Model) applyFilter() {
	if m.listing == nil {
		return
	}
	m.rebuildTable()
}

func (m *Model) filteredRows() []kube.Row {
	if m.listing == nil {
		return nil
	}
	f := strings.ToLower(m.filter)
	if f == "" {
		return m.listing.Rows
	}
	var out []kube.Row
	for _, r := range m.listing.Rows {
		if strings.Contains(strings.ToLower(r.Name), f) {
			out = append(out, r)
		}
	}
	return out
}

// rebuildTable recreates the table with columns, filter and rows sized
// to the current window.
func (m *Model) rebuildTable() {
	if m.listing == nil {
		return
	}
	body := m.bodyHeight()
	if body < 3 {
		body = 3
	}

	colsSpec := m.listing.Columns
	nsCol := -1
	if m.kube.Namespace == "all" && m.resource.Namespaced {
		colsSpec = append([]kube.Column{{Title: "NAMESPACE", Width: 18}}, colsSpec...)
		nsCol = 0
	}
	avail := m.width - 4
	sum := 0
	for _, c := range colsSpec {
		sum += c.Width
	}
	scale := 1.0
	if sum > avail {
		scale = float64(avail) / float64(sum)
	}

	cols := make([]tableColumn, 0, len(colsSpec))
	for _, c := range colsSpec {
		w := int(float64(c.Width) * scale)
		if w < 4 {
			w = 4
		}
		cols = append(cols, tableColumn{Title: c.Title, Width: w})
	}

	rows := make([]tableRow, 0)
	for _, r := range m.filteredRows() {
		cells := make([]string, 0, len(r.Cells)+1)
		if nsCol >= 0 {
			cells = append(cells, r.Namespace)
		}
		for i, cell := range r.Cells {
			cells = append(cells, colorizeCell(colsSpec[nsCol+1+i].Title, cell))
		}
		rows = append(rows, cells)
	}

	m.tview.setColumns(cols)
	m.tview.setRows(rows)
	m.tview.setHeight(body - 2) // header + separator take two lines
}

// bodyHeight is the height available for the table/viewport body.
// The frame layout is exactly: header 2 + overlay + body + status 1 +
// footer 1 = height. Keep it exact: the renderer drops lines from the
// TOP of frames taller than the window.
func (m *Model) bodyHeight() int {
	h := m.height - 4 // header 2, status 1, footer 1
	h -= m.overlayH
	if h < 3 {
		h = 3
	}
	return h
}

// wrapText word-wraps s to width, hard-breaking unbreakable tokens.
func wrapText(s string, width int) string {
	if width < 4 {
		width = 4
	}
	var out []string
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimRight(line, " \t")
		if line == "" {
			out = append(out, "")
			continue
		}
		for len(line) > width {
			// find a space to break at
			cut := -1
			for i := width; i > 0; i-- {
				if line[i-1] == ' ' {
					cut = i
					break
				}
			}
			if cut == -1 {
				// hard break on a colon or just at width
				cut = width
			}
			out = append(out, strings.TrimRight(line[:cut], " "))
			line = strings.TrimLeft(line[cut:], " ")
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}
