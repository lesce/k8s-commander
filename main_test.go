package main

import "testing"

func TestParseFlags(t *testing.T) {
	t.Setenv("K8S_COMMANDER_KUBECONFIG", "/from/env:a:/b")

	// env default applies when no flag is given
	got, err := parseFlags(nil)
	if err != nil {
		t.Fatalf("parseFlags: %v", err)
	}
	if got != "/from/env:a:/b" {
		t.Errorf("default = %q, want env value", got)
	}

	// the flag wins over the env default; colon lists pass through
	got, err = parseFlags([]string{"--kubeconfig", "/cluster-a"})
	if err != nil || got != "/cluster-a" {
		t.Errorf("flag = (%q, %v), want /cluster-a", got, err)
	}
	got, err = parseFlags([]string{"--kubeconfig=/a:/b"})
	if err != nil || got != "/a:/b" {
		t.Errorf("flag list = (%q, %v), want /a:/b", got, err)
	}

	// unset env, no flag: empty means "let kubectl decide"
	t.Setenv("K8S_COMMANDER_KUBECONFIG", "")
	got, err = parseFlags(nil)
	if err != nil || got != "" {
		t.Errorf("empty = (%q, %v), want empty", got, err)
	}
}
