package cli_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"tether/internal/cli"
	"tether/internal/config"
	"tether/internal/oauth"
)

var _ = Describe("Interactive tether init wizard and raw-TTY Tab completion", func() {
	It("completes single, ambiguous LCP, and comma-separated directories and masks passwords", func() {
		sandbox := GinkgoT().TempDir()
		userHome := filepath.Join(sandbox, "userhome")
		projAlpha := filepath.Join(userHome, "Projects", "alpha-workspace")
		projArchA := filepath.Join(userHome, "Projects", "arch-core")
		projArchB := filepath.Join(userHome, "Projects", "arch-tools")
		plainFile := filepath.Join(userHome, "Projects", "alpha-file.txt")

		for _, d := range []string{projAlpha, projArchA, projArchB} {
			Expect(os.MkdirAll(d, 0o755)).To(Succeed())
		}
		_ = os.WriteFile(plainFile, []byte("not a dir"), 0o644)

		sep := string(filepath.Separator)

		comp1, cands1 := cli.CompleteDirectoryInput("~/Projects/alp", userHome)
		Expect(comp1).To(Equal(projAlpha + sep))
		Expect(cands1).To(BeEmpty())

		comp2, cands2 := cli.CompleteDirectoryInput("~/Projects/ar", userHome)
		wantLCP := filepath.Join(userHome, "Projects", "arch-")
		Expect(comp2).To(Equal(wantLCP))
		Expect(cands2).To(Equal([]string{"arch-core/", "arch-tools/"}))

		comp3, _ := cli.CompleteDirectoryInput(projAlpha+", ~/Projects/arch-t", userHome)
		Expect(comp3).To(Equal(projAlpha + ", " + projArchB + sep))

		var termOut bytes.Buffer
		ed := cli.NewInteractiveEditor(bytes.NewBufferString("~/Projects/alx\x7fp\t\r"), &termOut, true, userHome)
		line, err := ed.ReadLine("Dir: ", true)
		Expect(err).NotTo(HaveOccurred())
		Expect(line).To(Equal(projAlpha + sep))

		var pwOut bytes.Buffer
		edPw := cli.NewInteractiveEditor(bytes.NewBufferString("Secr3t!Pass#9X\x7f\r"), &pwOut, true, userHome)
		pw, pwErr := edPw.ReadPassword("Password: ")
		Expect(pwErr).NotTo(HaveOccurred())
		Expect(pw).To(Equal("Secr3t!Pass#9"))
		Expect(pwOut.String()).NotTo(ContainSubstring("Secr3t"))

		edAbort := cli.NewInteractiveEditor(bytes.NewBufferString("~/Proj\x03"), &termOut, true, userHome)
		_, err = edAbort.ReadLine("Dir: ", true)
		Expect(err).To(Equal(cli.ErrInitAborted))
	})

	It("enforces home-root and password guardrails on first run and preserves settings on re-run", func() {
		home := tempHome()
		sandbox := GinkgoT().TempDir()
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
		Expect(code).To(Equal(2))
		Expect(errBuf.String()).To(ContainSubstring("tether config init"))

		httpsPrefix := "https" + "://"
		origin8443 := httpsPrefix + "localhost:8443"
		origin10000 := httpsPrefix + "localhost:10000"

		wsAPrefix := filepath.Join(filepath.Dir(realWSA), "ws-aq")
		wsBPrefix := filepath.Join(filepath.Dir(realWSB), "ws-pr")
		firstInputs := strings.Join([]string{
			"~",
			wsAPrefix + "\t",
			wsBPrefix + "\t",
			"",
			"8443",
			origin8443,
			"",
			"short1!A",
			"Str0ng!Pass#26",
			"Str0ng!Pass#26",
			"y",
			"n",
		}, "\r") + "\r"

		getenvRaw := func(k string) string {
			switch k {
			case "TETHER_HOME":
				return home
			case "TETHER_INIT_RAW_MODE":
				return "1"
			case "TETHER_TAILSCALE_BIN":
				return "/nonexistent/tailscale"
			case "TETHER_SCHTASKS_BIN":
				return "/nonexistent/schtasks"
			default:
				return ""
			}
		}

		out.Reset()
		errBuf.Reset()
		code = cli.RunWithIO([]string{"init", "--no-launchd", "--no-funnel"}, strings.NewReader(firstInputs), &out, &errBuf, getenvRaw, func() (string, error) {
			return userHome, nil
		}, nil)
		Expect(code).To(Equal(0), "stdout=%s stderr=%s", out.String(), errBuf.String())
		Expect(out.String()).To(ContainSubstring("[1/4]"))
		Expect(out.String()).To(ContainSubstring("[4/4]"))
		Expect(out.String()).NotTo(ContainSubstring("/5]"))
		Expect(out.String()).To(ContainSubstring("refusing home root"))
		Expect(out.String()).To(ContainSubstring("at least 12 characters"))
		Expect(out.String()).NotTo(ContainSubstring("Str0ng!Pass#26"))
		Expect(oauth.HasPairingPassword(home)).To(BeTrue())

		saved1, exists, err := config.Show(home)
		Expect(err).NotTo(HaveOccurred())
		Expect(exists).To(BeTrue())
		wantRoots := realWSA + ", " + realWSB
		Expect(saved1.WorkspaceRoots).To(Equal(wantRoots))
		Expect(saved1.FunnelPort).To(Equal(8443))
		Expect(saved1.PublicBaseURL).To(Equal(origin8443))
		Expect(saved1.AquariumPluginRoot).To(Equal(realAqPlugin))

		rerunInputs := strings.Join([]string{
			"n",
			"y",
			"10000",
			"",
			"n",
			"n",
			"y",
			"n",
		}, "\r") + "\r"

		out.Reset()
		errBuf.Reset()
		code = cli.RunWithIO([]string{"init", "--no-autostart", "--no-funnel"}, strings.NewReader(rerunInputs), &out, &errBuf, getenvRaw, func() (string, error) {
			return userHome, nil
		}, nil)
		Expect(code).To(Equal(0), "stdout=%s stderr=%s", out.String(), errBuf.String())

		saved2, _, err := config.Show(home)
		Expect(err).NotTo(HaveOccurred())
		Expect(saved2.WorkspaceRoots).To(Equal(wantRoots))
		Expect(saved2.FunnelPort).To(Equal(10000))
		Expect(saved2.PublicBaseURL).To(Equal(origin10000))
	})

	It("supports ~\\ tilde expansion, Windows drive-root Tab completion, case-insensitive matching, and Ctrl+W on backslashes", func() {
		Expect(cli.ExpandTildeDir(`~\Projects`, "/Users/demo")).To(Equal(filepath.Join("/Users/demo", "Projects")))
		Expect(cli.ExpandTildeDir(`~/Projects`, "/Users/demo")).To(Equal(filepath.Join("/Users/demo", "Projects")))
		Expect(cli.ExpandTildeDir(`~`, "/Users/demo")).To(Equal(filepath.Clean("/Users/demo")))

		type fakeEntry struct {
			name string
			dir  bool
		}
		tree := map[string][]fakeEntry{
			`C:\`: {
				{name: "Projects", dir: true},
				{name: "Program Files", dir: true},
				{name: "pagefile.sys", dir: false},
			},
			`C:\Projects`: {
				{name: "AlphaApp", dir: true},
				{name: "alpha-tools", dir: true},
				{name: "BetaService", dir: true},
				{name: "notes.txt", dir: false},
			},
			`C:\Users\demo`: {
				{name: "Workspaces", dir: true},
			},
		}
		readDir := func(dir string) ([]os.DirEntry, error) {
			items, ok := tree[dir]
			if !ok {
				return nil, os.ErrNotExist
			}
			out := make([]os.DirEntry, 0, len(items))
			for _, it := range items {
				out = append(out, fakeDirEntry(it))
			}
			return out, nil
		}
		isDir := func(full string) bool {
			for parent, items := range tree {
				for _, it := range items {
					cand := parent + `\` + it.name
					if strings.HasSuffix(parent, `\`) {
						cand = parent + it.name
					}
					if strings.EqualFold(cand, full) {
						return it.dir
					}
				}
			}
			return false
		}

		// Bare drive letter expands C: -> C:\.
		cDrive, cands := cli.CompleteDirectoryInputWithOSForTest(`C:`, `C:\Users\demo`, true, readDir, isDir)
		Expect(cDrive).To(Equal(`C:\`))
		Expect(cands).To(BeEmpty())

		// Drive root Tab lists directories without doubling backslashes.
		cRoot, cands := cli.CompleteDirectoryInputWithOSForTest(`C:\`, `C:\Users\demo`, true, readDir, isDir)
		Expect(cRoot).To(Equal(`C:\Pro`))
		Expect(cands).To(Equal([]string{"Program Files/", "Projects/"}))

		// Case-insensitive prefix matching with both / and \ separators.
		cSingle, cands := cli.CompleteDirectoryInputWithOSForTest(`C:/proj`, `C:\Users\demo`, true, readDir, isDir)
		Expect(cSingle).To(Equal(`C:\Projects\`))
		Expect(cands).To(BeEmpty())

		cMulti, cands := cli.CompleteDirectoryInputWithOSForTest(`C:\Projects\alp`, `C:\Users\demo`, true, readDir, isDir)
		Expect(cMulti).To(Equal(`C:\Projects\Alpha`))
		Expect(cands).To(Equal([]string{"AlphaApp/", "alpha-tools/"}))

		// ~\ expansion on Windows Tab completion.
		cTilde, cands := cli.CompleteDirectoryInputWithOSForTest(`~\work`, `C:\Users\demo`, true, readDir, isDir)
		Expect(cTilde).To(Equal(`C:\Users\demo\Workspaces\`))
		Expect(cands).To(BeEmpty())

		// Ctrl+W deletes a backslash-delimited Windows path segment.
		var outBuf bytes.Buffer
		ed := cli.NewInteractiveEditor(bytes.NewBufferString(`C:\Projects\Alpha`+"\x17\r"), &outBuf, true, `C:\Users\demo`)
		got, err := ed.ReadLine("Dir: ", false)
		Expect(err).NotTo(HaveOccurred())
		Expect(got).To(Equal(`C:\Projects\`))
	})
})

type fakeDirEntry struct {
	name string
	dir  bool
}

func (e fakeDirEntry) Name() string { return e.name }
func (e fakeDirEntry) IsDir() bool  { return e.dir }
func (e fakeDirEntry) Type() os.FileMode {
	if e.dir {
		return os.ModeDir
	}
	return 0
}
func (e fakeDirEntry) Info() (os.FileInfo, error) { return nil, os.ErrNotExist }
