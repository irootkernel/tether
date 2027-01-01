//go:build windows

package workspace_test

import (
	"os"
	"path/filepath"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"tether/internal/config"
	"tether/internal/workspace"
)

var _ = Describe("Windows PowerShell commit guard and login environment", func() {
	It("enforces the Aquarium commit gate across PowerShell quoting, comments, here-strings, and assignments", func() {
		validTrailerMsg := "[FEAT] Add Windows Named Pipe IPC\n\nAquarium-Workflow: aquarium:task-handler\nAquarium-Epic: EPIC-010\nAquarium-Task: TASK-042"

		cases := []struct {
			name            string
			command         string
			isRoadmapRepo   bool
			allowTaskCommit bool
			wantErrCode     string
		}{
			{
				name:          "blocks bare git.exe commit in roadmap repo",
				command:       `git.exe commit -m "wip"`,
				isRoadmapRepo: true,
				wantErrCode:   "COMMIT_GATE_DENIED",
			},
			{
				name:          "blocks uppercase GIT.EXE via full Windows path",
				command:       `"C:\Program Files\Git\cmd\GIT.EXE" -C C:\Users\dev\repo commit -m "wip"`,
				isRoadmapRepo: true,
				wantErrCode:   "COMMIT_GATE_DENIED",
			},
			{
				name:          "blocks PowerShell call operator & git.exe commit",
				command:       `& "C:\Program Files\Git\cmd\git.exe" commit -m "wip"`,
				isRoadmapRepo: true,
				wantErrCode:   "COMMIT_GATE_DENIED",
			},
			{
				name:          "blocks commit inside subexpression $()",
				command:       `Write-Output $(git.exe commit -m "wip")`,
				isRoadmapRepo: true,
				wantErrCode:   "COMMIT_GATE_DENIED",
			},
			{
				name:          "blocks commit inside if script block",
				command:       `if ($true) { git commit -m "wip" }`,
				isRoadmapRepo: true,
				wantErrCode:   "COMMIT_GATE_DENIED",
			},
			{
				name:          "blocks commit inside try/catch script block",
				command:       `try { git.exe commit -m "wip" } catch {}`,
				isRoadmapRepo: true,
				wantErrCode:   "COMMIT_GATE_DENIED",
			},
			{
				name:          "blocks commit inside invoked script block & {}",
				command:       `& { git commit -m "wip" }`,
				isRoadmapRepo: true,
				wantErrCode:   "COMMIT_GATE_DENIED",
			},
			{
				name:          "blocks commit inside ForEach-Object % script block",
				command:       `1..1 | % { git commit -m "wip" }`,
				isRoadmapRepo: true,
				wantErrCode:   "COMMIT_GATE_DENIED",
			},
			{
				name:          "blocks spaced variable assignment to git commit",
				command:       `$out = git commit -m "wip"`,
				isRoadmapRepo: true,
				wantErrCode:   "COMMIT_GATE_DENIED",
			},
			{
				name:          "blocks $null assignment to git commit",
				command:       `$null = git commit -m "wip"`,
				isRoadmapRepo: true,
				wantErrCode:   "COMMIT_GATE_DENIED",
			},
			{
				name:          "blocks glued variable assignment to git commit",
				command:       `$x=git commit -m "wip"`,
				isRoadmapRepo: true,
				wantErrCode:   "COMMIT_GATE_DENIED",
			},
			{
				name:          "blocks glued += assignment to git commit",
				command:       `$x+=git commit -m "wip"`,
				isRoadmapRepo: true,
				wantErrCode:   "COMMIT_GATE_DENIED",
			},
			{
				name:          "blocks typed variable assignment [string]$out = git commit",
				command:       `[string]$out = git commit -m "wip"`,
				isRoadmapRepo: true,
				wantErrCode:   "COMMIT_GATE_DENIED",
			},
			{
				name:          "blocks spaced typed variable assignment [string] $out = git commit",
				command:       `[string] $out = git commit -m "wip"`,
				isRoadmapRepo: true,
				wantErrCode:   "COMMIT_GATE_DENIED",
			},
			{
				name:          "blocks glued typed variable assignment [string]$x=git commit",
				command:       `[string]$x=git commit -m "wip"`,
				isRoadmapRepo: true,
				wantErrCode:   "COMMIT_GATE_DENIED",
			},
			{
				name:          "blocks braced variable assignment ${out} = git commit",
				command:       `${out} = git commit -m "wip"`,
				isRoadmapRepo: true,
				wantErrCode:   "COMMIT_GATE_DENIED",
			},
			{
				name:          "blocks inline block comment preceding git commit",
				command:       `<# note #> git commit -m "wip"`,
				isRoadmapRepo: true,
				wantErrCode:   "COMMIT_GATE_DENIED",
			},
			{
				name:          "blocks multiline block comment containing unmatched quote before git commit",
				command:       "<# don't #>\ngit commit -m \"wip\"",
				isRoadmapRepo: true,
				wantErrCode:   "COMMIT_GATE_DENIED",
			},
			{
				name:          "blocks git commit following here-string closed with trailing method call",
				command:       "Write-Output @\"\nhi\n\"@.Trim()\ngit commit -m \"wip\"",
				isRoadmapRepo: true,
				wantErrCode:   "COMMIT_GATE_DENIED",
			},
			{
				name:          "blocks git commit separated by bare carriage return",
				command:       "Write-Output ok\rgit commit -m \"wip\"",
				isRoadmapRepo: true,
				wantErrCode:   "COMMIT_GATE_DENIED",
			},
			{
				name:          "blocks commit after braced ${env:AQUARIUM_COMMIT_GATE} when commit message lacks trailers",
				command:       `${env:AQUARIUM_COMMIT_GATE} = 'task-commit-v1'; git commit -m "wip"`,
				isRoadmapRepo: true,
				wantErrCode:   "COMMIT_GATE_DENIED",
			},
			{
				name:          "allows commit with braced ${env:AQUARIUM_COMMIT_GATE} and valid trailers",
				command:       `${env:AQUARIUM_COMMIT_GATE} = 'task-commit-v1'; git commit -m '` + validTrailerMsg + `'`,
				isRoadmapRepo: true,
			},
			{
				name:          "blocks commit when gate is set AFTER commit",
				command:       `git commit -m "` + strings.ReplaceAll(validTrailerMsg, "\n", "`n") + `"; $env:AQUARIUM_COMMIT_GATE = "task-commit-v1"`,
				isRoadmapRepo: true,
				wantErrCode:   "COMMIT_GATE_DENIED",
			},
			{
				name:          "allows commit with PowerShell $env:AQUARIUM_COMMIT_GATE and backtick escapes",
				command:       "$env:AQUARIUM_COMMIT_GATE = \"task-commit-v1\"\ngit.exe commit -m \"[FEAT] Add Windows `\"pipe`\" support`n`nAquarium-Workflow: aquarium:task-handler`nAquarium-Epic: EPIC-010`nAquarium-Task: TASK-042\"",
				isRoadmapRepo: true,
			},
			{
				name:          "allows commit with single-quoted case-insensitive $ENV:aquarium_commit_gate",
				command:       `$ENV:aquarium_commit_gate='task-commit-v1'; & "git.exe" -C C:\work\repo commit -m '[FIX] Handle ''quoted'' args` + "\n\nAquarium-Workflow: aquarium:task-handler\nAquarium-Epic: EPIC-010\nAquarium-Task: TASK-042'",
				isRoadmapRepo: true,
			},
			{
				name:            "allows commit with double-quoted PowerShell here-string piped to -F -",
				command:         "@\"\n" + validTrailerMsg + "\n\"@ | & \"C:\\Program Files\\Git\\cmd\\git.exe\" commit -F -",
				isRoadmapRepo:   true,
				allowTaskCommit: true,
			},
			{
				name:            "allows commit with bare-CR here-string piped to -F -",
				command:         "@\"\r" + validTrailerMsg + "\r\"@ | git.exe commit -F -",
				isRoadmapRepo:   true,
				allowTaskCommit: true,
			},
			{
				name:            "ignores block-commented here-string before real here-string piped to -F -",
				command:         "<# @\"\nfake\n\"@ #>\n@\"\n" + validTrailerMsg + "\n\"@ | git.exe commit -F -",
				isRoadmapRepo:   true,
				allowTaskCommit: true,
			},
			{
				name:            "allows commit with single-quoted PowerShell here-string piped to --file -",
				command:         "@'\n" + validTrailerMsg + "\n'@ | git.exe commit --file -",
				isRoadmapRepo:   true,
				allowTaskCommit: true,
			},
			{
				name:          "allows commit with double-double-quote escaping in -m",
				command:       "$env:AQUARIUM_COMMIT_GATE=task-commit-v1; git commit -m \"[FEAT] Support \"\"quoted\"\" text`n`nAquarium-Workflow: aquarium:task-handler`nAquarium-Epic: EPIC-010`nAquarium-Task: TASK-042\"",
				isRoadmapRepo: true,
			},
			{
				name:          "does not misclassify git commit text inside PowerShell here-string",
				command:       "Write-Output @\"\ngit commit -m \"not a command\"\n& \"C:\\Program Files\\Git\\cmd\\git.exe\" commit\n\"@",
				isRoadmapRepo: true,
			},
			{
				name:          "does not misclassify git commit text inside single-quoted here-string",
				command:       "Write-Output @'\ngit.exe commit -m 'still just text'\n'@",
				isRoadmapRepo: true,
			},
			{
				name:            "rejects authorized commit missing trailers",
				command:         `& "git.exe" commit -m "[FEAT] Missing trailers"`,
				isRoadmapRepo:   true,
				allowTaskCommit: true,
				wantErrCode:     "COMMIT_GATE_DENIED",
			},
			{
				name:          "allows unrestricted git commit outside roadmap repo",
				command:       `git.exe commit -m "chore: regular repo"`,
				isRoadmapRepo: false,
			},
			{
				name:          "blocks git commit after ASCII single quote closed by Unicode U+2019",
				command:       "Set-Content a.md 'text\u2019; git commit -m \u2018msg\u2019",
				isRoadmapRepo: true,
				wantErrCode:   "COMMIT_GATE_DENIED",
			},
			{
				name:          "blocks git commit after mixed Unicode single quotes U+2018 U+201A U+201B",
				command:       "Write-Output \u2018a'; Write-Output \u201ab\u201b; git.exe commit -m \u2018wip\u2019",
				isRoadmapRepo: true,
				wantErrCode:   "COMMIT_GATE_DENIED",
			},
			{
				name:          "blocks git commit after mixed ASCII and Unicode double quotes U+201C U+201D U+201E",
				command:       "Write-Output \"a\u201d; Write-Output \u201eb\u201c; git commit -m \u201cwip\u201d",
				isRoadmapRepo: true,
				wantErrCode:   "COMMIT_GATE_DENIED",
			},
			{
				name:          "allows gated commit with doubled mixed Unicode single and double quote escapes",
				command:       "$env:AQUARIUM_COMMIT_GATE = \u201ctask-commit-v1\u201d; git commit -m \u2018[FIX] Handle '\u2019quoted\u201b\u201a text\n\nAquarium-Workflow: aquarium:task-handler\nAquarium-Epic: EPIC-010\nAquarium-Task: TASK-042\u2019",
				isRoadmapRepo: true,
			},
			{
				name:            "allows commit with Unicode single-quoted here-string piped to -F -",
				command:         "@\u2018\n" + validTrailerMsg + "\n\u2019@ | git.exe commit -F -",
				isRoadmapRepo:   true,
				allowTaskCommit: true,
			},
			{
				name:            "allows commit with Unicode double-quoted here-string piped to -F -",
				command:         "@\u201c\n" + validTrailerMsg + "\n\u201d@ | git.exe commit -F -",
				isRoadmapRepo:   true,
				allowTaskCommit: true,
			},
			{
				name:          "ignores git commit text inside Unicode here-string",
				command:       "Write-Output @\u2018\ngit commit -m \u2018not a command\u2019\n\u2019@",
				isRoadmapRepo: true,
			},
		}

		for _, tc := range cases {
			By(tc.name)
			err := workspace.ValidateCommandCommitGate(tc.command, tc.isRoadmapRepo, tc.allowTaskCommit)
			if tc.wantErrCode == "" {
				Expect(err).NotTo(HaveOccurred(), "case=%s", tc.name)
			} else {
				assertDomainErrCode(err, tc.wantErrCode)
			}
		}
	})

	It("builds a deduplicated Windows login PATH ordering mise, local, Go, Scoop, and WinGet", func() {
		mgr := workspace.NewManager(
			func() (config.Config, error) { return config.Default(), nil },
			func(k string) string {
				if strings.EqualFold(k, "LOCALAPPDATA") {
					return `C:\Users\Demo\AppData\Local`
				}
				return os.Getenv(k)
			},
			func() (string, error) { return `C:\Users\Demo`, nil },
		)

		env := mgr.BuildLoginEnv(true)
		var pathVal string
		pathCount := 0
		hasGitPrompt := false
		hasCommitGate := false
		for _, kv := range env {
			eq := strings.IndexByte(kv, '=')
			if eq <= 0 {
				continue
			}
			k, v := kv[:eq], kv[eq+1:]
			if strings.EqualFold(k, "PATH") {
				pathCount++
				pathVal = v
			}
			if kv == "GIT_TERMINAL_PROMPT=0" {
				hasGitPrompt = true
			}
			if kv == "AQUARIUM_COMMIT_GATE=task-commit-v1" {
				hasCommitGate = true
			}
		}

		Expect(pathCount).To(Equal(1))
		Expect(hasGitPrompt).To(BeTrue())
		Expect(hasCommitGate).To(BeTrue())

		wantOrder := []string{
			`C:\Users\Demo\AppData\Local\mise\shims`,
			`C:\Users\Demo\.local\bin`,
			`C:\Users\Demo\go\bin`,
			`C:\Users\Demo\scoop\shims`,
			`C:\Users\Demo\AppData\Local\Microsoft\WinGet\Links`,
		}
		segs := filepath.SplitList(pathVal)
		Expect(len(segs)).To(BeNumerically(">=", len(wantOrder)))
		for i, want := range wantOrder {
			Expect(strings.EqualFold(segs[i], want)).To(BeTrue(), "Path[%d] = %q, want %q", i, segs[i], want)
		}
	})
})
