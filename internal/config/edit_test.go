package config

import (
	"reflect"
	"strings"
	"testing"
)

func TestSetKeepsTheRestOfTheFile(t *testing.T) {
	src := "# mine\nowners = [\"a\"]   # who\nrefresh_seconds = 60\n\n# by comment\n[approval_comment]\napprove = \"ok # yes\" # text\n"
	steps := []struct{ key, text, want string }{
		{"owners", "b, c,", "# mine\nowners = [\"b\", \"c\"]   # who\nrefresh_seconds = 60\n\n# by comment\n[approval_comment]\napprove = \"ok # yes\" # text\n"},
		{"approval_comment.approve", `say "go" \ #1`, "# mine\nowners = [\"a\"]   # who\nrefresh_seconds = 60\n\n# by comment\n[approval_comment]\napprove = \"say \\\"go\\\" \\\\ #1\" # text\n"},
		{"notifications", "true", "# mine\nowners = [\"a\"]   # who\nrefresh_seconds = 60\nnotifications = true\n\n# by comment\n[approval_comment]\napprove = \"ok # yes\" # text\n"},
		{"approval_comment.enabled", "true", "# mine\nowners = [\"a\"]   # who\nrefresh_seconds = 60\n\n# by comment\n[approval_comment]\napprove = \"ok # yes\" # text\nenabled = true\n"},
	}
	for _, s := range steps {
		got, err := Set(src, s.key, s.text)
		if err != nil || got != s.want {
			t.Errorf("%s: %v\n%s\nwant\n%s", s.key, err, got, s.want)
		}
	}
}

func TestSetRefusesWhatLoadWouldRefuse(t *testing.T) {
	for key, text := range map[string]string{"refresh_seconds": "5", "active_days": "x", "owners": "no spaces", "deploy_workflow": "../x", "deploy_repos": "a/b", "nope": "1", "runners": "maybe"} {
		if got, err := Set("repo_limit = 5\n", key, text); err == nil || got != "repo_limit = 5\n" {
			t.Errorf("%s = %s: err %v, file %q", key, text, err, got)
		}
	}
}

// Every key the file accepts is on the options screen, and can be written from
// scratch, next to a table, and read back the same.
func TestEveryOptionCanBeSet(t *testing.T) {
	other := map[string]string{"owners": "a, b", "include": "a/[b,c]*, a/d", "exclude": "a/x", "runner_repos": "a/b", "deploy_workflow": "d.yml", "deploy_repos": "a/b: r.yml@*, a/c: d.yml",
		"approval_comment.authors": "me", "approval_comment.sha_pattern": "at {sha}", "approval_comment.approve": "y", "approval_comment.reject": "n"}
	for _, src := range []string{"", "[approval_comment]\n", "# c\r\nrepo_limit = 7 # x\r\n[ approval_comment ]\r\nenabled = false\r\n"} {
		for _, o := range Options {
			text := other[o.Key]
			switch v := Default().Value(o.Key).(type) {
			case bool:
				text = map[bool]string{true: "false", false: "true"}[v]
			case int:
				text = "30"
			}
			out, err := Set(src, o.Key, text)
			if err != nil {
				t.Fatalf("%s in %q: %v", o.Key, src, err)
			}
			if c, _ := Parse(out); c.Text(o.Key) != text {
				t.Errorf("%s in %q: read back %q, want %q\n%s", o.Key, src, c.Text(o.Key), text, out)
			}
			if Intro[o.Tab] == "" || len(o.Help) > 3*66-12 { // three lines of an 72-column terminal
				t.Errorf("%s: no introduction to its group, or a help of %d characters", o.Key, len(o.Help))
			}
			if o.Label == "" || o.Help == "" || len(o.Label) > 20 {
				t.Errorf("%s: label or help missing or too long", o.Key)
			}
		}
	}
	fields := reflect.TypeFor[Config]().NumField() - 1 + reflect.TypeFor[CommentRule]().NumField()
	if fields != len(Options) {
		t.Errorf("%d settings, %d options: add the new one to Options and Value", fields, len(Options))
	}
}

func TestSummary(t *testing.T) {
	for src, want := range map[string]string{
		"": "you and your orgs|not set|needed|shown|off|on|every 60 seconds",
		"owners = [\"acme\"]\ndeploy_repos = [\"acme/a: d.yml\"]\nrequire_approval = false":                   "acme|1 by repo|not needed|",
		"deploy_workflow = \"d.yml\"\ndeploy_repos = [\"acme/a: e.yml\"]\n[approval_comment]\nenabled = true": "you and your orgs|d.yml + 1 by repo|needed, comments count|",
	} {
		c, err := Parse(src)
		if err != nil {
			t.Fatal(err)
		}
		got := ""
		for _, l := range c.Summary() {
			got += l[1] + "|"
		}
		if !strings.HasPrefix(got, want) {
			t.Errorf("%q:\n got %s\nwant %s", src, got, want)
		}
	}
}
