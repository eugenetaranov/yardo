package awsconf

import (
	"fmt"
	"strings"
)

// Keep settings and credentials in their original files. Every line,
// including nested settings and blank lines, becomes an INI comment.
const disabledPrefix = "# yardo-disabled: "

func (c *Config) DisabledProfiles() []string {
	var names []string
	for _, p := range c.profiles(true) {
		names = append(names, p.Name)
	}
	return names
}

// CheckRemoval also protects roles which may be re-enabled later.
func (c *Config) CheckRemoval(name string) error {
	if !c.Has(name) {
		return fmt.Errorf("no AWS profile %s", name)
	}
	for _, p := range append(c.Profiles(), c.profiles(true)...) {
		if p.Name != name && p.Source == name {
			return fmt.Errorf("%s is the source of %s. Change or remove %s first", name, p.Name, p.Name)
		}
	}
	return nil
}

func (c *Config) DisabledUsesSession(name string) bool {
	for _, p := range c.profiles(true) {
		if p.Session == name {
			return true
		}
	}
	return false
}

func (c *Config) SetDisabled(name string, disabled bool) error {
	if !c.Has(name) {
		return fmt.Errorf("no AWS profile %s", name)
	}
	if disabled {
		if err := c.CheckRemoval(name); err != nil {
			return err
		}
	}
	files := map[*file]string{c.config: configName(name), c.creds: name}
	for f, label := range files {
		var seen bool
		for _, s := range f.sections {
			if s.name != label {
				continue
			}
			if seen {
				return fmt.Errorf("duplicate profile %s in %s. Resolve it before changing the profile", name, f.path)
			}
			seen = true
			for _, l := range s.trailing {
				t := strings.TrimSpace(l)
				if t != "" && !strings.HasPrefix(t, "#") && !strings.HasPrefix(t, ";") {
					return fmt.Errorf("unexpected setting after disabled profile %s in %s", name, f.path)
				}
			}
		}
	}
	for f, label := range files {
		if s := f.find(label); s != nil && s.disabled != disabled {
			s.disabled = disabled
			c.dirty[f] = true
		}
	}
	return nil
}
