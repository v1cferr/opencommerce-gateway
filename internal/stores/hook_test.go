package stores

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const hook = "../../.claude/hooks/store-policy.py"

// runHook gives the hook one call of a tool, as Claude Code does, and returns
// the reason of a refusal, and the message that the person sees.
func runHook(t *testing.T, data, scratch, agent, tool, field, value string) (denied, message string) {
	t.Helper()
	in, err := json.Marshal(map[string]any{
		"session_id": "s", "agent_id": agent, "scratchpad_dir": scratch, "hook_event_name": "PreToolUse",
		"tool_name": tool, "tool_input": map[string]string{field: value},
	})
	if err != nil {
		t.Fatal(err)
	}
	return pipeHook(t, data, in)
}

func pipeHook(t *testing.T, data string, in []byte) (denied, message string) {
	t.Helper()
	if _, err := exec.LookPath("python3"); err != nil && os.Getenv("CI") == "" {
		t.Skip("python3 is not here")
	}
	cmd := exec.CommandContext(t.Context(), "python3", "-I", hook, data) //nolint:gosec // our own script
	cmd.Stdin = bytes.NewReader(in)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("%v: it may never fail, or an exit code of 2 would stop the tool", err)
	}
	if len(out) == 0 {
		return "", ""
	}
	var r struct {
		SystemMessage      string
		HookSpecificOutput struct{ HookEventName, PermissionDecision, PermissionDecisionReason string }
	}
	if err := json.Unmarshal(out, &r); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	h := r.HookSpecificOutput
	if h.PermissionDecision != "" && (h.PermissionDecision != "deny" || h.HookEventName != "PreToolUse" || h.PermissionDecisionReason == "") {
		t.Fatalf("%s", out)
	}
	return h.PermissionDecisionReason, r.SystemMessage
}

const fixtures = "testdata/policy"

// The hook and the gateway read the same files, and must say the same.
func TestTheHookStopsWhatTheGatewayStops(t *testing.T) {
	scratch := t.TempDir()
	for _, c := range policyCases(t) {
		// What is only stopped the first time was seen before.
		runHook(t, fixtures, scratch, "", "WebFetch", "url", c.URL)
		for tool, in := range map[string][2]string{
			"WebFetch": {"url", c.URL}, "Bash": {"command", "curl -s '" + c.URL + "' | head"}, "mcp__chrome__navigate": {"url", c.URL},
		} {
			denied, msg := runHook(t, fixtures, scratch, "", tool, in[0], in[1])
			if (denied != "") != (c.Says == "stop") || msg != "" {
				t.Errorf("%s: %s of %s: %q, %q", c.Case, tool, c.URL, denied, msg)
			}
		}
	}
}

func TestTheHookFindsTheHostsOfACommand(t *testing.T) {
	scratch := t.TempDir()
	for command, stops := range map[string]bool{
		"curl www.proibida.com.br": true,
		"cd /tmp && /usr/bin/curl -s \\\n  https://u:pw@proibida.com.br/x":                        true,
		"for h in www.proibida.com.br a.example; do curl https://$h/; done":                       true,
		"wget -qO- proibida.com.br/robots.txt":                                                    true,
		"https www.proibida.com.br":                                                               true,
		"curl https://leitor.example/https://www.proibida.com.br/p":                               true,
		"curl 'https://leitor.example/?u=https%3A%2F%2Fwww.proibida.com.br'":                      true,
		"python3 - <<E\nimport urllib.request as r\nr.urlopen('https://' + 'proibida.com.br')\nE": true,
		"go run ./get.go https://www.proibida.com.br/p":                                           true,
		"gateway stores check -dir x www.proibida.com.br":                                         true,
		"gateway stores policy www.proibida.com.br && curl https://www.proibida.com.br/":          true,

		"gateway stores policy https://www.proibida.com.br/p":                                      false,
		"go run ./cmd/gateway stores policy https://www.proibida.com.br":                           false,
		"grep -rn proibida.com.br docs":                                                            false,
		"git commit -m 'docs: why www.proibida.com.br is blocked'":                                 false,
		"python3 -c \"print('proibida.com.br')\"":                                                  false,
		"python3 -I - <<'E'\nopen('docs/x.md','a').write('see https://www.proibida.com.br')\nE":    false,
		"python3 -c \"print('https://www.proibida.com.br')\"":                                      false,
		"python3 - <<E\nimport subprocess as s\ns.run(['curl', 'https://www.proibida.com.br'])\nE": true,
		"python3 - <<E\nimport socket\nsocket.create_connection(('www.proibida.com.br', 443))\nE":  true,
		"python3 - <<E\nprint(1)\nE\npython3 get.py https://www.proibida.com.br/p":                 true,
		"node --input-type=module -e \"await fetch('https://www.proibida.com.br')\"":               true,
		"go test ./internal/stores":                                                                false,
		"curl -s https://api.github.com/repos/v1cferr/x":                                           false,
		"curl http://127.0.0.1:8080/healthz":                                                       false,
	} {
		denied, msg := runHook(t, fixtures, scratch, "", "Bash", "command", command)
		if (denied != "") != stops || msg != "" {
			t.Errorf("%s: %q, %q", command, denied, msg)
		}
		if stops && (!strings.Contains(denied, "proibida.com.br") || !strings.Contains(denied, "do not allow robots")) {
			t.Errorf("%s: it does not say which host, and why: %q", command, denied)
		}
	}
}

// On 2027-01-01 nothing was known of most of the stores that were read, so a
// list of stops is not enough.
func TestTheHookStopsAStoreThatNobodyLookedAtOnce(t *testing.T) {
	scratch := t.TempDir()
	first := func(agent, command string) bool {
		denied, _ := runHook(t, fixtures, scratch, agent, "Bash", "command", command)
		if denied != "" && !strings.Contains(denied, "robots.txt") {
			t.Errorf("%s: it does not say what to do first: %q", command, denied)
		}
		return denied != ""
	}
	if first("a", "curl https://www.nova.com.br/robots.txt") {
		t.Error("robots.txt is how to find out")
	}
	if !first("a", "curl https://www.nova.com.br/") || first("a", "curl https://www.nova.com.br/termos") {
		t.Error("it has to stop the first page, and only the first time")
	}
	if !first("b", "curl https://www.nova.com.br/") {
		t.Error("what one agent was told, another does not know")
	}
	for _, c := range []string{"curl https://developers.plataforma.com.br/docs", "curl https://go.dev/dl/", "curl https://www.aberta.com.br/p", "go run ./x nova2.com.br"} {
		if first("a", c) {
			t.Errorf("%s: stopped", c)
		}
	}
	if !first("a", "curl https://www.pergunte.com.br/") {
		t.Error("the catalog says to ask it first")
	}
}

func TestTheHookLetsTheToolRunWhenItFails(t *testing.T) {
	const secret = "token-of-somebody"
	for name, f := range map[string]func() (string, string){
		"no data": func() (string, string) {
			return runHook(t, t.TempDir(), t.TempDir(), "", "Bash", "command", "curl -H "+secret+" https://www.proibida.com.br")
		},
		"no JSON": func() (string, string) { return pipeHook(t, fixtures, []byte(secret)) },
		"a command that is no text": func() (string, string) {
			return pipeHook(t, fixtures, []byte(`{"tool_name":"Bash","tool_input":{"command":["`+secret+`"]}}`))
		},
	} {
		if denied, msg := f(); denied != "" || !strings.Contains(msg, "did not check") || strings.Contains(msg, secret) {
			t.Errorf("%s: %q, %q", name, denied, msg)
		}
	}
	if denied, _ := runHook(t, fixtures, t.TempDir(), "", "Bash", "command", "curl -H 'Authorization: "+secret+"' https://www.proibida.com.br/?k="+secret); denied == "" || strings.Contains(denied, secret) {
		t.Errorf("it shows what was in the command: %q", denied)
	}
}

// command runs one of the commands of the settings, as Claude Code does.
func command(t *testing.T, line, dir, in string) (string, error) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "sh", "-c", line) //nolint:gosec // our own settings
	cmd.Env = append(os.Environ(), "CLAUDE_PROJECT_DIR="+dir)
	cmd.Stdin = strings.NewReader(in)
	out, err := cmd.Output()
	return string(out), err
}

// The command in the settings has to find the script, and must not stop every
// tool when an old branch does not have it: python3 exits with 2 then.
func TestTheSettingsRunTheHook(t *testing.T) {
	b, err := os.ReadFile("../../.claude/settings.json")
	if err != nil {
		t.Fatal(err)
	}
	var s struct {
		Hooks struct {
			PreToolUse, SessionStart []struct {
				Matcher string
				Hooks   []struct{ Type, Command string }
			}
		}
	}
	if err := json.Unmarshal(b, &s); err != nil || len(s.Hooks.PreToolUse) != 1 || len(s.Hooks.PreToolUse[0].Hooks) != 1 || len(s.Hooks.SessionStart) != 1 {
		t.Fatalf("%+v, %v", s, err)
	}
	run := func(dir string) (string, error) {
		return command(t, s.Hooks.PreToolUse[0].Hooks[0].Command, dir, `{"tool_name":"WebFetch","tool_input":{"url":"https://www.polishop.com.br/"}}`)
	}
	if _, err := exec.LookPath("python3"); err != nil && os.Getenv("CI") == "" {
		t.Skip("python3 is not here")
	}
	if out, err := run("../.."); err != nil || !strings.Contains(out, `"deny"`) {
		t.Errorf("%s, %v", out, err)
	}
	none := t.TempDir()
	for _, tool := range []string{"sh", "test"} {
		if p, err := exec.LookPath(tool); err == nil && os.Symlink(p, filepath.Join(none, tool)) != nil {
			t.Fatal("no link")
		}
	}
	t.Run("without python3", func(t *testing.T) {
		t.Setenv("PATH", none)
		if out, err := run("../.."); out != "" || err != nil {
			t.Errorf("every tool would show an error: %q, %v", out, err)
		}
		told, err := command(t, s.Hooks.SessionStart[0].Hooks[0].Command, "../..", "{}")
		if err != nil || !strings.Contains(told, "python3") || !json.Valid([]byte(told)) {
			t.Errorf("nobody is told: %q, %v", told, err)
		}
	})
	if told, err := command(t, s.Hooks.SessionStart[0].Hooks[0].Command, "../..", "{}"); told != "" || err != nil {
		t.Errorf("with python3 there is nothing to say: %q, %v", told, err)
	}
	var exit *exec.ExitError
	if out, err := run(t.TempDir()); out != "" || !errors.As(err, &exit) || exit.ExitCode() != 1 || len(exit.Stderr) == 0 {
		t.Errorf("without the script: %q, %v", out, err)
	}
}
