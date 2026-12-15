# k8s-commander
![](screenshot.png "screenshot")
A fast, read-only kubectl TUI. Browse Kubernetes resources, describe
objects, stream pod logs, execute shell and switch between cluster contexts and
namespaces.


## Keys

| Key           | Action                                                    |
|---------------|-----------------------------------------------------------|
| `↑/↓` or `j/k`| Move selection                                            |
| `1`–`6`       | Jump to pods · deployments · services · nodes · events · namespaces |
| `:`           | Jump to any resource type (`:ingresses`, `:crds`, `:cm`, …) |
| `/`           | Filter by name                                             |
| `enter`       | Describe the selected object                               |
| `l`           | Stream logs of the selected pod (container picker if multi-container) |
| `s`           | Shell into the selected pod (`kubectl exec -it`, bash → sh fallback) |
| `c`           | Switch cluster/context (kubeconfig file + context)        |
| `n`           | Switch namespace (or all namespaces)                       |
| `r`           | Refresh now                                                |
| `a`           | Pause/resume auto-refresh (every 5s)                      |
| `?`           | Help                                                       |
| `esc`         | Back one level · `q` quit                                  |

## Install

```sh
go install github.com/lesce/k8s-commander@latest   # once published
```

or from a checkout:

```sh
make            # builds ./bin/k8s-commander
make mock       # try it without a cluster, against a mock kubectl
```

Requires `kubectl` on your `PATH` (it is what k8s-commander drives —
auth, plugins and CRDs all come along for free). You can point it at a
different binary with `K8S_COMMANDER_KUBECTL=/path/to/kubectl`.

## Multiple clusters

```sh
# make the listed files the TUI's switchable clusters
k8s-commander --kubeconfig=$HOME/.kube/cluster-a:$HOME/.kube/cluster-b

# or set it once for every launch (k8s-commander only)
export K8S_COMMANDER_KUBECONFIG="$HOME/.kube/cluster-a:$HOME/.kube/cluster-b"
```

Each file becomes one **cluster** in the `c` picker, listed with its
contexts and cluster endpoint; selecting an entry pins BOTH the file
and the context for every kubectl call. Pinning the file is what makes
switching reliable: kubectl's merged view resolves duplicated context
names to the first file only, so kubeconfigs that reuse a context
name still switch correctly here. Contexts that don't collide work the
same way, and with a single-file or default kubeconfig the picker
behaves like a plain context list.

Unreadable or missing files are listed with a `✗` reason instead of
being hidden, and files that don't exist yet are ignored until they
do — so the same launch line works on machines with only one cluster.

Precedence: `--kubeconfig` flag > `K8S_COMMANDER_KUBECONFIG` env >
kubectl's own default (`$KUBECONFIG`, `~/.kube/config`).

## Design notes

- **Read-only UI.** k8s-commander itself never mutates your cluster;
  `s` suspends the TUI and drops you into an interactive
  `kubectl exec -it` shell — what you run inside the pod is up to you.
- **No client-go.** The app shells out to `kubectl`, which keeps the
  binary tiny, the dependency tree minimal, and behavior identical to
  the CLI you already trust (exec-credential auth flows included).
- Resource types are resolved from `kubectl api-resources`, so any
  resource — including CRDs — is addressable via `:`, by plural, kind or
  shortname.
- Age, ready counts, restarts, node roles, ports and other columns are
  parsed from the same JSON `kubectl get -o json` returns.

## Development

```sh
make test     # unit + full-UI e2e tests against a mock kubectl
make lint     # gofmt + go vet
```

The test suite runs the real TUI end-to-end against
`cmd/mock-kubectl`, a fake kubectl with embedded fixtures — no cluster
needed. `scripts/drive.py` renders a real PTY frame for manual checks:

```sh
python3 scripts/drive.py -w 3 -- env \
  K8S_COMMANDER_KUBECTL="$PWD/bin/mock-kubectl" "$PWD/bin/k8s-commander"
```