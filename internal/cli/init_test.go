package cli_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"tether/internal/cli"
	"tether/internal/config"
	"tether/internal/oauth"
)

func TestRawTabDirectoryCompletionAndEditingKeys(t *testing.T) {
	t.Parallel()

	sandbox := t.TempDir()
	userHome := filepath.Join(sandbox, "userhome")
	projAlpha := filepath.Join(userHome, "Projects", "alpha-workspace")
	projArchA := filepath.Join(userHome, "Projects", "arch-core")
	projArchB := filepath.Join(userHome, "Projects", "arch-tools")
	plainFile := filepath.Join(userHome, "Projects", "alpha-file.txt")

	for _, d := range []string{projAlpha, projArchA, projArchB} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", d, err)
		}
	}
	_ = os.WriteFile(plainFile, []byte("not a dir"), 0o644)

	// 1. Single match ignores non-directory alpha-file.txt and appends trailing "/".
	comp1, cands1 := cli.CompleteDirectoryInput("~/Projects/alp", userHome)
	if comp1 != projAlpha+"/" || len(cands1) != 0 {
		t.Fatalf("expected unique dir completion %q, got %q (cands=%v)", projAlpha+"/", comp1, cands1)
	}

	// 2. Ambiguous prefix completes Longest Common Prefix ("arch-") and returns directory candidates.
	comp2, cands2 := cli.CompleteDirectoryInput("~/Projects/ar", userHome)
	wantLCP := filepath.Join(userHome, "Projects", "arch-")
	if comp2 != wantLCP || len(cands2) != 2 || cands2[0] != "arch-core/" || cands2[1] != "arch-tools/" {
		t.Fatalf("expected LCP %q and 2 candidates, got comp=%q cands=%v", wantLCP, comp2, cands2)
	}

	// 3. Comma-separated multi-directory completion completes the segment after the comma!
	comp3, _ := cli.CompleteDirectoryInput(projAlpha+", ~/Projects/arch-t", userHome)
	wantMulti := projAlpha + ", " + projArchB + "/"
	if comp3 != wantMulti {
		t.Fatalf("expected multi-dir completion %q, got %q", wantMulti, comp3)
	}

	// 4. Raw-mode InteractiveEditor processes Tab, Backspace, and Enter end-to-end.
	var termOut bytes.Buffer
	ed := cli.NewInteractiveEditor(bytes.NewBufferString("~/Projects/alx\x7fp\t\r"), &termOut, true, userHome)
	line, err := ed.ReadLine("Dir: ", true)
	if err != nil || line != projAlpha+"/" {
		t.Fatalf("raw editor Tab+Backspace failed: line=%q err=%v", line, err)
	}

	// 5. Masked ReadPassword never echoes plaintext password characters!
	var pwOut bytes.Buffer
	edPw := cli.NewInteractiveEditor(bytes.NewBufferString("Secr3t!Pass#9X\x7f\r"), &pwOut, true, userHome)
	pw, pwErr := edPw.ReadPassword("Password: ")
	if pwErr != nil || pw != "Secr3t!Pass#9" {
		t.Fatalf("ReadPassword failed: pw=%q err=%v", pw, pwErr)
	}
	if strings.Contains(pwOut.String(), "Secr3t") {
		t.Fatalf("ReadPassword leaked plaintext password to terminal output: %q", pwOut.String())
	}

	// 6. Ctrl+C aborts cleanly with ErrInitAborted.
	edAbort := cli.NewInteractiveEditor(bytes.NewBufferString("~/Proj\x03"), &termOut, true, userHome)
	if _, err := edAbort.ReadLine("Dir: ", true); err != cli.ErrInitAborted {
		t.Fatalf("expected ErrInitAborted on Ctrl+C, got %v", err)
	}
}

func TestInteractiveInitMultiDirectoryGuardrailsPasswordAndReRunKeepOrChange(t *testing.T) {
	t.Parallel()

	home := tempHome(t)
	sandbox := t.TempDir()
	userHome := filepath.Join(sandbox, "uh")
	wsA := filepath.Join(sandbox, "roots", "ws-aquarium")
	wsB := filepath.Join(sandbox, "roots", "ws-product")
	aqPlugin := filepath.Join(wsA, "aquarium", "plugins", "aquarium")
	_ = os.MkdirAll(filepath.Join(userHome, ".ssh"), 0o700)
	_ = os.MkdirAll(filepath.Join(wsA, "tether", ".git"), 0o755)
	_ = os.MkdirAll(filepath.Join(wsB, "app", ".git"), 0o755)
	_ = os.MkdirAll(filepath.Join(aqPlugin, "skills"), 0o755)
	realWSA, _ := filepath.EvalSymlinks(wsA)
	realWSB, _ := filepath.EvalSymlinks(wsB)
	realAqPlugin, _ := filepath.EvalSymlinks(aqPlugin)

	// 1. Non-TTY `tether init` fails fast with exit 2 without touching <TETHER_HOME>.
	var out, errBuf bytes.Buffer
	code := cli.RunWithIO(
		[]string{"init"},
		strings.NewReader(""),
		&out,
		&errBuf,
		func(k string) string {
			if k == "TETHER_HOME" {
				return home
			}
			return ""
		},
		func() (string, error) { return userHome, nil },
		nil,
	)
	if code != 2 || !strings.Contains(errBuf.String(), "tether config init") {
		t.Fatalf("expected exit 2 non-TTY hint on piped `tether init`, got code=%d stderr=%q", code, errBuf.String())
	}

	// 2. First-run raw-mode `tether init --no-launchd --no-funnel`:
	//    - Rejects raw $HOME ("~") as workspace root!
	//    - Autocompletes wsA & wsB via <Tab>
	//    - Rejects weak password ("short1!A"), accepts 12+ char complex password ("Str0ng!Pass#26") + confirm!
	httpsPrefix := "https" + "://"
	origin8443 := httpsPrefix + "localhost:8443"
	origin10000 := httpsPrefix + "localhost:10000"

	wsAPrefix := filepath.Join(filepath.Dir(realWSA), "ws-aq")
	wsBPrefix := filepath.Join(filepath.Dir(realWSB), "ws-pr")
	firstInputs := strings.Join([]string{
		"~",              // rejected ($HOME root guard!)
		wsAPrefix + "\t", // Directory #1 autocompleted via Tab!
		wsBPrefix + "\t", // Directory #2 autocompleted via Tab!
		"",               // finish directory loop
		"8443",           // Funnel port
		origin8443,       // Public base URL
		"",               // default_runtime [tui]
		"",               // tui_session [multi-session empty]
		"",               // accept auto-detected aquarium_plugin_root
		"short1!A",       // rejected (< 12 chars!)
		"Str0ng!Pass#26", // valid 14-char complex password
		"Str0ng!Pass#26", // confirm password
		"y",              // Write configuration?
		"n",              // Start tether daemon now?
	}, "\r") + "\r"

	getenvRaw := func(k string) string {
		switch k {
		case "TETHER_HOME":
			return home
		case "TETHER_INIT_RAW_MODE":
			return "1"
		case "TETHER_TAILSCALE_BIN":
			return "/nonexistent/tailscale"
		default:
			return ""
		}
	}

	out.Reset()
	errBuf.Reset()
	code = cli.RunWithIO([]string{"init", "--no-launchd", "--no-funnel"}, strings.NewReader(firstInputs), &out, &errBuf, getenvRaw, func() (string, error) {
		return userHome, nil
	}, nil)
	if code != 0 {
		t.Fatalf("first-time tether init failed: code=%d out=%s stderr=%s", code, out.String(), errBuf.String())
	}
	if !strings.Contains(out.String(), "refusing home root") || !strings.Contains(out.String(), "at least 12 characters") {
		t.Fatalf("expected raw $HOME and <12-char password rejection messages in init output: %s", out.String())
	}
	if strings.Contains(out.String(), "Str0ng!Pass#26") {
		t.Fatalf("tether init must never echo plaintext password: %s", out.String())
	}
	if !oauth.HasPairingPassword(home) {
		t.Fatalf("expected oauth/password.json to be created by tether init")
	}

	saved1, exists, err := config.Show(home)
	if err != nil || !exists {
		t.Fatalf("config.Show after init failed: exists=%v err=%v", exists, err)
	}
	wantRoots := realWSA + ", " + realWSB
	if saved1.WorkspaceRoots != wantRoots || saved1.FunnelPort != 8443 || saved1.PublicBaseURL != origin8443 || saved1.AquariumPluginRoot != realAqPlugin {
		t.Fatalf("unexpected saved config after first init: %#v", saved1)
	}

	// 3. Re-running `tether init`: keeps workspace_roots ("n"), switches Funnel port to 10000, keeps Herdr ("n"), Aquarium ("n"), AND keeps existing password ("n")!
	rerunInputs := strings.Join([]string{
		"n",     // Change workspace_roots? [y/N] -> keep existing 2 roots!
		"y",     // Change Funnel port or public_base_url? [y/N] -> yes!
		"10000", // New Funnel port
		"",      // Accept rewritten :10000 URL!
		"n",     // Change Herdr runtime defaults? [y/N]
		"n",     // Change aquarium_plugin_root? [y/N]
		"n",     // Change OAuth pairing password? [y/N]
		"y",     // Write configuration?
		"n",     // Start tether daemon now?
	}, "\r") + "\r"

	out.Reset()
	errBuf.Reset()
	code = cli.RunWithIO([]string{"init", "--no-launchd", "--no-funnel"}, strings.NewReader(rerunInputs), &out, &errBuf, getenvRaw, func() (string, error) {
		return userHome, nil
	}, nil)
	if code != 0 {
		t.Fatalf("re-run tether init failed: code=%d out=%s stderr=%s", code, out.String(), errBuf.String())
	}

	saved2, _, err := config.Show(home)
	if err != nil {
		t.Fatalf("config.Show after re-run failed: %v", err)
	}
	if saved2.WorkspaceRoots != wantRoots || saved2.FunnelPort != 10000 || saved2.PublicBaseURL != origin10000 {
		t.Fatalf("unexpected saved config after re-run port switch: %#v", saved2)
	}
}

func TestInitAutoSuggestsFreePortAndDistinguishesTailscaleServe(t *testing.T) {
	t.Parallel()

	home := tempHome(t)
	sandbox := t.TempDir()
	userHome := filepath.Join(sandbox, "uh")
	ws := filepath.Join(sandbox, "roots", "ws-main")
	_ = os.MkdirAll(filepath.Join(ws, "repo", ".git"), 0o755)
	realWS, _ := filepath.EvalSymlinks(ws)

	fakeTS := filepath.Join(sandbox, "fake-ts.sh")
	httpPrefix := "http" + "://"
	script := "#!/bin/sh\n" +
		"if [ \"$1\" = \"status\" ]; then\n" +
		"  echo '{\"Self\":{\"DNSName\":\"demo.example.\"}}'\n" +
		"  exit 0\n" +
		"fi\n" +
		"if [ \"$1\" = \"funnel\" ] && [ \"$2\" = \"status\" ]; then\n" +
		"  echo '{\"Web\":{\"demo.example:443\":{\"Handlers\":{\"/\":{\"Proxy\":\"" + httpPrefix + "127.0.0.1:7676\"}}},\"demo.example:8443\":{\"Handlers\":{\"/\":{\"Proxy\":\"" + httpPrefix + "127.0.0.1:8766\"}}}},\"AllowFunnel\":{\"demo.example:443\":true}}'\n" +
		"  exit 0\n" +
		"fi\n" +
		"exit 0\n"
	if err := os.WriteFile(fakeTS, []byte(script), 0o755); err != nil {
		t.Fatalf("write fakeTS: %v", err)
	}

	inputs := strings.Join([]string{
		realWS,           // Directory #1
		"",               // finish directories
		"",               // Funnel HTTPS port -> accepts auto-suggested [10000]!
		"",               // Public HTTPS base URL -> accepts :10000 URL!
		"",               // default_runtime [tui]
		"",               // tui_session
		"-",              // skip aquarium_plugin_root
		"Str0ng!Pass#26", // OAuth pairing password
		"Str0ng!Pass#26", // Confirm password
		"y",              // Write configuration?
		"n",              // Start daemon now?
	}, "\r") + "\r"

	var out, errBuf bytes.Buffer
	code := cli.RunWithIO(
		[]string{"init", "--no-launchd", "--no-funnel"},
		strings.NewReader(inputs),
		&out,
		&errBuf,
		func(k string) string {
			switch k {
			case "TETHER_HOME":
				return home
			case "TETHER_INIT_RAW_MODE":
				return "1"
			case "TETHER_TAILSCALE_BIN":
				return fakeTS
			default:
				return ""
			}
		},
		func() (string, error) { return userHome, nil },
		nil,
	)
	if code != 0 {
		t.Fatalf("tether init with occupied 443+8443 failed: code=%d out=%s stderr=%s", code, out.String(), errBuf.String())
	}
	rendered := out.String()
	if !strings.Contains(rendered, "active Funnel :443") || !strings.Contains(rendered, "active Tailscale Serve :8443") {
		t.Fatalf("expected Funnel vs Tailscale Serve distinction in output:\n%s", rendered)
	}
	if !strings.Contains(rendered, "[10000]:") {
		t.Fatalf("expected auto-suggested [10000] default prompt:\n%s", rendered)
	}

	saved, _, err := config.Show(home)
	if err != nil || saved.FunnelPort != 10000 {
		t.Fatalf("expected saved FunnelPort=10000, got cfg=%#v err=%v", saved, err)
	}
}
