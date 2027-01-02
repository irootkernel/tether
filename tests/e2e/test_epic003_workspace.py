"""Black-box E2E tests for EPIC-003 workspace containment, fs_read/fs_edit, term_exec commit guard, and aquarium_load."""

from __future__ import annotations

import base64
import hashlib
import json
import os
import subprocess
import urllib.error
import urllib.parse
import urllib.request
from pathlib import Path

from _support import NEUTRAL_CWD


class _NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):  # type: ignore[override]
        return None


def _run_cli(
    binary: Path,
    args: list[str],
    home: Path,
    extra_env: dict[str, str] | None = None,
) -> subprocess.CompletedProcess[str]:
    env = os.environ.copy()
    env["TETHER_HOME"] = str(home)
    if extra_env:
        env.update(extra_env)
    return subprocess.run(
        [str(binary), *args],
        cwd=NEUTRAL_CWD,
        env=env,
        capture_output=True,
        text=True,
        check=False,
    )


def _pair_and_get_token(binary: Path, home: Path, base: str) -> str:
    cb_uri = "http" + "://127.0.0.1:54322/cb"
    init_res = _run_cli(
        binary, ["oauth", "init-client", "--redirect-uri", cb_uri, "--json"], home
    )
    assert init_res.returncode == 0, init_res.stderr
    client = json.loads(init_res.stdout)["data"]

    pair_res = _run_cli(binary, ["oauth", "pair", "--json"], home)
    assert pair_res.returncode == 0, pair_res.stderr
    pair_code = json.loads(pair_res.stdout)["data"]["pairing_code"]

    verifier = "epic003_pkce_verifier_0123456789_abcdefghijklmnopqrstuvwxyz"
    challenge = (
        base64.urlsafe_b64encode(hashlib.sha256(verifier.encode("ascii")).digest())
        .rstrip(b"=")
        .decode("ascii")
    )
    opener = urllib.request.build_opener(_NoRedirect)
    auth_body = urllib.parse.urlencode(
        {
            "response_type": "code",
            "client_id": client["client_id"],
            "redirect_uri": cb_uri,
            "code_challenge": challenge,
            "code_challenge_method": "S256",
            "pairing_code": pair_code,
        }
    ).encode("utf-8")
    try:
        opener.open(
            urllib.request.Request(
                f"{base}/oauth/authorize", data=auth_body, method="POST"
            )
        )
        raise AssertionError("expected 302")
    except urllib.error.HTTPError as exc:
        loc = exc.headers["Location"]

    code = urllib.parse.parse_qs(urllib.parse.urlparse(loc).query)["code"][0]
    tok_body = urllib.parse.urlencode(
        {
            "grant_type": "authorization_code",
            "code": code,
            "redirect_uri": cb_uri,
            "client_id": client["client_id"],
            "client_secret": client["client_secret"],
            "code_verifier": verifier,
        }
    ).encode("utf-8")
    with urllib.request.urlopen(
        urllib.request.Request(f"{base}/oauth/token", data=tok_body, method="POST")
    ) as resp:
        return json.loads(resp.read().decode("utf-8"))["access_token"]


def _mcp_tool_call(base: str, token: str, name: str, arguments: dict) -> dict:
    req = urllib.request.Request(
        f"{base}/mcp",
        data=json.dumps(
            {
                "jsonrpc": "2.0",
                "id": 1,
                "method": "tools/call",
                "params": {"name": name, "arguments": arguments},
            }
        ).encode("utf-8"),
        headers={
            "Authorization": f"Bearer {token}",
            "Content-Type": "application/json",
        },
        method="POST",
    )
    with urllib.request.urlopen(req) as resp:
        return json.loads(resp.read().decode("utf-8"))["result"]


def test_epic003_workspace_fs_term_exec_commit_guard_and_aquarium_load(
    tether_bin: Path, short_tether_home: Path, tmp_path: Path
) -> None:
    ws_root = tmp_path / "ws"
    repo_dir = ws_root / "sample-repo"
    (repo_dir / ".git").mkdir(parents=True)
    (repo_dir / ".git" / "HEAD").write_text("ref: refs/heads/main\n", encoding="utf-8")
    (repo_dir / "docs" / "roadmap").mkdir(parents=True)
    (repo_dir / "docs" / "roadmap" / "README.md").write_text(
        "# Sample Roadmap\n", encoding="utf-8"
    )

    aq_root = tmp_path / "aquarium"
    (aq_root / "skills" / "task-commit" / "references").mkdir(parents=True)
    (aq_root / "references").mkdir(parents=True)
    (aq_root / "skills" / "task-commit" / "SKILL.md").write_text(
        "# Live Task Commit\n", encoding="utf-8"
    )
    (aq_root / "skills" / "task-commit" / "references" / "trailers.md").write_text(
        "# Trailers Guide\n", encoding="utf-8"
    )
    (aq_root / "references" / "shared-rules.md").write_text(
        "# Shared Rules\n", encoding="utf-8"
    )

    agents_skills_root = tmp_path / "agents-skills"
    (agents_skills_root / "use-gaori" / "references").mkdir(parents=True)
    (agents_skills_root / "use-gaori" / "SKILL.md").write_text(
        "# Use Gaori Paired Skill\n", encoding="utf-8"
    )
    (agents_skills_root / "use-gaori" / "references" / "fallbacks.md").write_text(
        "# Gaori Fallbacks\n", encoding="utf-8"
    )
    (agents_skills_root / "report-channel").mkdir(parents=True)
    (agents_skills_root / "report-channel" / "SKILL.md").write_text(
        "# Report Channel Skill\n", encoding="utf-8"
    )
    (agents_skills_root / "unlisted-tool").mkdir(parents=True)
    (agents_skills_root / "unlisted-tool" / "SKILL.md").write_text(
        "# Unlisted Tool\n", encoding="utf-8"
    )

    _run_cli(tether_bin, ["config", "init", "--json"], short_tether_home)
    cfg_path = short_tether_home / "config.yaml"
    cfg_txt = cfg_path.read_text(encoding="utf-8")
    cfg_txt = cfg_txt.replace(
        'workspace_roots: ""', f"workspace_roots: {json.dumps(str(ws_root))}"
    ).replace(
        'aquarium_plugin_root: ""',
        f"aquarium_plugin_root: {json.dumps(str(aq_root))}",
    )
    cfg_path.write_text(cfg_txt, encoding="utf-8")

    start = _run_cli(
        tether_bin,
        ["daemon", "start", "--listen-addr", "127.0.0.1:0", "--json"],
        short_tether_home,
        extra_env={"TETHER_AGENTS_SKILLS_ROOT": str(agents_skills_root)},
    )
    assert start.returncode == 0, start.stderr
    base = "http" + f"://{json.loads(start.stdout)['data']['listen_addr']}"

    try:
        token = _pair_and_get_token(tether_bin, short_tether_home, base)

        ws_list = _mcp_tool_call(base, token, "workspace_list", {})
        assert ws_list["isError"] is False
        assert ws_list["structuredContent"]["projects"][0]["slug"] == "sample-repo"

        edit_res = _mcp_tool_call(
            base,
            token,
            "fs_edit",
            {
                "workspace": "sample-repo",
                "rel_path": "notes.txt",
                "replacement": "alpha\nbeta\n",
                "create": True,
            },
        )
        assert edit_res["isError"] is False

        read_res = _mcp_tool_call(
            base,
            token,
            "fs_read",
            {"workspace": "sample-repo", "rel_path": "notes.txt"},
        )
        assert read_res["structuredContent"]["content"] == "alpha\nbeta\n"

        # Escape blocked.
        esc_res = _mcp_tool_call(
            base,
            token,
            "fs_read",
            {"workspace": "sample-repo", "rel_path": "../../etc/passwd"},
        )
        assert esc_res["isError"] is True
        assert (
            esc_res["structuredContent"]["error"]["code"] == "WORKSPACE_OUTSIDE_ROOTS"
        )

        # Raw git commit blocked inside roadmap repository.
        commit_res = _mcp_tool_call(
            base,
            token,
            "term_exec",
            {"workspace": "sample-repo", "command": 'git commit -m "wip"'},
        )
        assert commit_res["isError"] is True
        assert commit_res["structuredContent"]["error"]["code"] == "COMMIT_GATE_DENIED"

        # aquarium_load returns live SKILL.md + available_refs and normalizes $aquarium: / SKILL.md inputs.
        aq_res = _mcp_tool_call(base, token, "aquarium_load", {"skill": "task-commit"})
        assert aq_res["isError"] is False
        assert "# Live Task Commit" in aq_res["structuredContent"]["content"]
        assert aq_res["structuredContent"]["available_refs"] == [
            "references/trailers.md"
        ]

        norm_res = _mcp_tool_call(
            base,
            token,
            "aquarium_load",
            {"skill": " $aquarium:task-commit ", "ref_path": "SKILL.md"},
        )
        assert norm_res["isError"] is False
        assert norm_res["structuredContent"]["skill"] == "task-commit"
        assert norm_res["structuredContent"]["ref_path"] == ""
        assert norm_res["structuredContent"]["available_refs"] == [
            "references/trailers.md"
        ]

        # Traversal ref_path still fails closed with AQUARIUM_INVALID_REF_PATH.
        trav_res = _mcp_tool_call(
            base,
            token,
            "aquarium_load",
            {"skill": "task-commit", "ref_path": "references/../SKILL.md"},
        )
        assert trav_res["isError"] is True
        assert (
            trav_res["structuredContent"]["error"]["code"]
            == "AQUARIUM_INVALID_REF_PATH"
        )

        # Missing reference populates available_skill_refs and available_shared_refs details.
        miss_res = _mcp_tool_call(
            base,
            token,
            "aquarium_load",
            {"skill": "aquarium:task-commit", "ref_path": "references/nonexistent.md"},
        )
        assert miss_res["isError"] is True
        miss_err = miss_res["structuredContent"]["error"]
        assert miss_err["code"] == "AQUARIUM_REF_NOT_FOUND"
        assert miss_err["available_skill_refs"] == ["references/trailers.md"]
        assert miss_err["available_shared_refs"] == ["references/shared-rules.md"]

        # Paired use-{tool} and allowlisted fallback resolve from TETHER_AGENTS_SKILLS_ROOT.
        gaori_res = _mcp_tool_call(base, token, "aquarium_load", {"skill": "use-gaori"})
        assert gaori_res["isError"] is False
        assert "# Use Gaori Paired Skill" in gaori_res["structuredContent"]["content"]
        assert gaori_res["structuredContent"]["available_refs"] == [
            "references/fallbacks.md"
        ]

        gaori_ref = _mcp_tool_call(
            base,
            token,
            "aquarium_load",
            {"skill": "$use-gaori", "ref_path": "references/fallbacks.md"},
        )
        assert gaori_ref["isError"] is False
        assert "# Gaori Fallbacks" in gaori_ref["structuredContent"]["content"]

        rep_res = _mcp_tool_call(
            base, token, "aquarium_load", {"skill": "report-channel"}
        )
        assert rep_res["isError"] is False
        assert "# Report Channel Skill" in rep_res["structuredContent"]["content"]

        # Non-allowlisted skills under agents skills root remain rejected.
        unlisted_res = _mcp_tool_call(
            base, token, "aquarium_load", {"skill": "unlisted-tool"}
        )
        assert unlisted_res["isError"] is True
        assert (
            unlisted_res["structuredContent"]["error"]["code"]
            == "AQUARIUM_SKILL_NOT_FOUND"
        )

        # Missing ref inside paired skill has empty available_shared_refs (no parent escape).
        paired_miss = _mcp_tool_call(
            base,
            token,
            "aquarium_load",
            {"skill": "use-gaori", "ref_path": "references/missing.md"},
        )
        assert paired_miss["isError"] is True
        paired_miss_err = paired_miss["structuredContent"]["error"]
        assert paired_miss_err["code"] == "AQUARIUM_REF_NOT_FOUND"
        assert paired_miss_err["available_skill_refs"] == ["references/fallbacks.md"]
        assert paired_miss_err["available_shared_refs"] == []
    finally:
        _run_cli(tether_bin, ["daemon", "stop", "--json"], short_tether_home)
