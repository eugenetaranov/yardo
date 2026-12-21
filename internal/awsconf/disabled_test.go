package awsconf

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDisableRestoreProfile(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".aws")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{"config": "[profile work]\nsso_session = org\ns3 =\n  max_concurrent_requests = 4\n\n[sso-session org]\nsso_region = west\n", "credentials": "[work]\naws_access_key_id = example\n# note\n[other]\nregion = east\n"}
	for file, data := range files {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	load := func() *Config {
		c, err := Load(home)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	c := load()
	for _, off := range []bool{true, false} {
		if err := c.SetDisabled("work", off); err != nil {
			t.Fatal(err)
		}
		if _, err := c.Save(true); err != nil {
			t.Fatal(err)
		}
		c = load()
		if _, ok := c.Profile("work"); ok == off || c.DisabledUsesSession("org") != off || !c.Has("work") {
			t.Fatal(c.Profiles(), c.DisabledProfiles())
		}
		for file, data := range files {
			got, err := os.ReadFile(filepath.Join(dir, file))
			if err != nil {
				t.Fatal(err)
			}
			if off && strings.Contains(string(got), "\naws_access_key_id") || !off && string(got) != data {
				t.Errorf("wrong %s contents", file)
			}
		}
	}
}
func TestDisabledRoleProtectsSource(t *testing.T) {
	c, _ := Load(t.TempDir())
	if err := c.AddKeys("source", "test", "example", "east"); err != nil {
		t.Fatal(err)
	}
	if err := c.AddRole("child", "source", "role", "", "", ""); err != nil {
		t.Fatal(err)
	}
	if err := c.SetDisabled("child", true); err != nil {
		t.Fatal(err)
	}
	if err := c.SetDisabled("source", true); err == nil {
		t.Fatal("disabled role loses source")
	}
	if !c.Remove("child") || len(c.DisabledProfiles()) != 0 {
		t.Fatal("disabled profile not removed")
	}
}
