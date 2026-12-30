"""Tests for ``decepticon-cli view``."""

from __future__ import annotations

import json
import urllib.error
import urllib.request
from pathlib import Path
from types import SimpleNamespace

import pytest

from decepticon.cli import view
from decepticon.tools.reporting import viewer

_SERVE_UNTIL_INTERRUPTED = view._serve_until_interrupted


@pytest.fixture(autouse=True)
def _no_blocking(monkeypatch: pytest.MonkeyPatch) -> list[bool]:
    waits: list[bool] = []
    monkeypatch.setattr(view, "_serve_until_interrupted", lambda: waits.append(True))
    return waits


def _envelope(workspace: Path) -> dict[str, object]:
    return {
        "url": "http://127.0.0.1:9999/?token=fixture",
        "host": "127.0.0.1",
        "port": 9999,
        "token": "fixture",
        "workspace": str(workspace),
    }


def test_view_json_prints_envelope(
    tmp_path: Path,
    monkeypatch: pytest.MonkeyPatch,
    capsys: pytest.CaptureFixture[str],
) -> None:
    calls: list[dict[str, object]] = []

    def fake_start_viewer(**kwargs: object) -> dict[str, object]:
        calls.append(kwargs)
        return _envelope(tmp_path)

    monkeypatch.setattr(view, "start_viewer", fake_start_viewer)
    code = view.main([str(tmp_path), "--no-open", "--json"])
    assert code == 0
    assert calls == [
        {
            "workspace": str(tmp_path.resolve()),
            "host": "127.0.0.1",
            "port": 0,
            "open_browser": False,
        }
    ]
    assert json.loads(capsys.readouterr().out) == _envelope(tmp_path)


def test_view_rejects_missing_workspace(
    tmp_path: Path,
    monkeypatch: pytest.MonkeyPatch,
    capsys: pytest.CaptureFixture[str],
) -> None:
    called = False

    def fake_start_viewer(**_kwargs: object) -> dict[str, object]:
        nonlocal called
        called = True
        return {}

    monkeypatch.setattr(view, "start_viewer", fake_start_viewer)
    missing = tmp_path / "missing"
    code = view.main([str(missing)])
    assert code == view.EXIT_CONFIG
    assert not called
    assert "workspace not found" in capsys.readouterr().err


def test_view_warns_when_binding_beyond_loopback(
    tmp_path: Path,
    monkeypatch: pytest.MonkeyPatch,
    capsys: pytest.CaptureFixture[str],
) -> None:
    monkeypatch.setattr(view, "start_viewer", lambda **_kwargs: _envelope(tmp_path))
    code = view.main([str(tmp_path), "--host", "0.0.0.0", "--no-open"])
    assert code == 0
    captured = capsys.readouterr()
    assert "binding beyond loopback" in captured.err
    assert "Decepticon viewer:" in captured.out


def _get(url: str) -> tuple[int, dict[str, object]]:
    try:
        with urllib.request.urlopen(url, timeout=5) as response:  # noqa: S310 - loopback test server
            return response.status, json.loads(response.read())
    except urllib.error.HTTPError as error:
        return error.code, json.loads(error.read())


def test_view_keeps_the_real_server_reachable_until_interrupted(
    tmp_path: Path,
    monkeypatch: pytest.MonkeyPatch,
    capsys: pytest.CaptureFixture[str],
) -> None:
    (tmp_path / "findings").mkdir()
    (tmp_path / "findings" / "vuln-001.json").write_text('{"id": "vuln-001", "severity": "low"}')
    observed: dict[str, object] = {}

    def wait_while_serving() -> None:
        envelope = json.loads(capsys.readouterr().out)
        base = f"http://127.0.0.1:{envelope['port']}"
        token = envelope["token"]
        observed["root"] = _get(f"{base}/?token={token}")
        observed["findings"] = _get(f"{base}/api/findings?token={token}")
        observed["anonymous"] = _get(f"{base}/")

    monkeypatch.setattr(view, "_serve_until_interrupted", wait_while_serving)
    assert view.main([str(tmp_path), "--no-open", "--json"]) == view.EXIT_OK

    status, root = observed["root"]
    assert status == 200 and "/api/findings" in root["routes"]
    status, findings = observed["findings"]
    assert status == 200 and findings["total"] == 1
    assert observed["anonymous"] == (401, {"error": "unauthorized"})


def test_view_waits_after_printing_the_envelope(
    tmp_path: Path,
    monkeypatch: pytest.MonkeyPatch,
    _no_blocking: list[bool],
) -> None:
    monkeypatch.setattr(view, "start_viewer", lambda **_kwargs: _envelope(tmp_path))
    assert view.main([str(tmp_path), "--no-open"]) == view.EXIT_OK
    assert _no_blocking == [True]


def test_serve_until_interrupted_returns_on_ctrl_c(monkeypatch: pytest.MonkeyPatch) -> None:
    class Interrupted:
        def wait(self) -> None:
            raise KeyboardInterrupt

    monkeypatch.setattr(view, "threading", SimpleNamespace(Event=Interrupted))
    assert _SERVE_UNTIL_INTERRUPTED() is None


def test_viewer_root_lists_routes_instead_of_404(tmp_path: Path) -> None:
    result = viewer.start_viewer(workspace=str(tmp_path), open_browser=False)
    status, body = _get(result["url"])
    assert status == 200
    assert body["service"] == "engagement viewer"
    assert "/api/status" in body["routes"]
