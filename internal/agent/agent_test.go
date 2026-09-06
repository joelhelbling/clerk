package agent

import "testing"

func TestResolvePrecedence(t *testing.T) {
	cases := []struct {
		name    string
		flag    string
		env     string
		want    string
	}{
		{"flag wins", "support-bot", "researcher", "support-bot"},
		{"env when no flag", "", "researcher", "researcher"},
		{"default when neither", "", "", "default"},
		{"empty flag falls through to env", "", "x", "x"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv(EnvVar, c.env)
			got, err := Resolve(c.flag)
			if err != nil {
				t.Fatal(err)
			}
			if got != c.want {
				t.Fatalf("Resolve(%q) with env=%q = %q, want %q", c.flag, c.env, got, c.want)
			}
		})
	}
}
