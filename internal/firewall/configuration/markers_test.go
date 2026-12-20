package configuration_test

import (
	"reflect"
	"strings"
	"testing"

	"snail_tool/internal/firewall/configuration"
	"snail_tool/internal/firewall/configuration/generate"
	"snail_tool/internal/firewall/configuration/ownership"
	"snail_tool/internal/firewall/forward/dockerbridge"
	"snail_tool/internal/firewall/internal/rules"
	"snail_tool/internal/firewall/settings/ping"
)

func TestFirewallMarkerMigration(t *testing.T) {
	content, err := generate.Build([]int{22}, false, false)
	if err != nil {
		t.Fatal(err)
	}
	want := []rules.Rule{{ID: "aaaaaaaa", Kind: "port", Ports: "443", Protocol: "tcp"}}
	for _, section := range []rules.Block{rules.AccessBlock, rules.ForwardBlock} {
		content, err = rules.ReplaceManagedRulesIn(content, want, section)
		if err != nil {
			t.Fatal(err)
		}
	}
	content, err = ping.Replace(content, true)
	if err != nil {
		t.Fatal(err)
	}
	old := content
	for _, name := range []string{"FIREWALL RULES", "FORWARD RULES", "DOCKER FORWARD", "PING"} {
		if strings.Count(old, "SNAIL "+name+" CONFIG =====") != 2 {
			t.Fatalf("missing markers for %s", name)
		}
		old = strings.ReplaceAll(old, "SNAIL "+name+" CONFIG =====", "SNAIL "+name+" =====")
	}
	if got, err := configuration.NormalizeMarkers(old); err != nil || got != content {
		t.Fatalf("unexpected migration: %v", err)
	}
	if field := ownership.Field([]byte(old), nil); field.Value != "已接管" {
		t.Fatal(field)
	}
	for _, section := range []rules.Block{rules.AccessBlock, rules.ForwardBlock} {
		got, err := rules.ManagedRulesIn(old, section)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("legacy rules lost: %v %v", got, err)
		}
		old, err = rules.ReplaceManagedRulesIn(old, got, section)
		if err != nil {
			t.Fatal(err)
		}
	}
	if enabled, found, err := ping.Read(old); err != nil || !enabled || !found {
		t.Fatalf("legacy ping: %v", err)
	}
	old, err = ping.Replace(old, true)
	if err != nil {
		t.Fatal(err)
	}
	updated, changed, err := dockerbridge.Replace(old, dockerbridge.State{Inbound: true})
	if err != nil || !changed || !strings.Contains(updated, configuration.BridgeMarkers.Begin) {
		t.Fatalf("bridge migration: %v", err)
	}
	if strings.Contains(updated, "__") {
		t.Fatal("unexpanded template marker")
	}
	if got, err := configuration.NormalizeMarkers(updated); err != nil || got != updated {
		t.Fatalf("not idempotent: %v", err)
	}
}
