"""Project-owned images are built locally and never pulled, and no default names upstream."""

from __future__ import annotations

import re
from pathlib import Path

import yaml

ROOT = Path(__file__).resolve().parents[1]
COMPOSE_FILES = ("docker-compose.yml", "docker-compose.havoc.yml", "docker-compose.quantum.yml")
RUNTIME_DEFAULTS = (
    "containers/openshell/gateway.docker.toml",
    "containers/openshell/gateway.podman.toml",
    "clients/launcher/internal/openshell/gateway.docker.toml.tmpl",
    "clients/launcher/internal/openshell/gateway.podman.toml.tmpl",
    "runtime/quantum-agent/src/sandbox/provision.rs",
    "runtime/quantum-agent/src/sandbox/public_web.rs",
    "packages/decepticon/decepticon/backends/openshell_local.py",
)


class _Loader(yaml.SafeLoader):
    pass


def _compose_tag(loader: yaml.SafeLoader, _suffix: str, node: yaml.Node) -> object:
    if isinstance(node, yaml.ScalarNode):
        return loader.construct_scalar(node)
    if isinstance(node, yaml.SequenceNode):
        return loader.construct_sequence(node)
    return loader.construct_mapping(node)


_Loader.add_multi_constructor("!", _compose_tag)


def _services() -> list[tuple[str, str, dict]]:
    found = []
    for name in COMPOSE_FILES:
        data = yaml.load((ROOT / name).read_text(), Loader=_Loader) or {}
        for service, spec in (data.get("services") or {}).items():
            if isinstance(spec, dict) and "image" in spec:
                found.append((name, service, spec))
    return found


def test_project_images_are_hirbaa_and_never_pulled() -> None:
    project = [(f, s, spec) for f, s, spec in _services() if spec["image"].startswith("hirbaa/")]
    assert len(project) >= 12
    for file, service, spec in project:
        assert spec.get("pull_policy") == "never", (file, service)


def test_no_compose_service_uses_an_upstream_application_image() -> None:
    for file, service, spec in _services():
        assert "bittersecurity" not in spec["image"].lower(), (file, service, spec["image"])
        assert not re.match(r"^decepticon-[a-z-]+(:|$)", spec["image"]), (file, service)


def test_runtime_defaults_never_name_an_upstream_image() -> None:
    for name in RUNTIME_DEFAULTS:
        assert "ghcr.io/bittersecurity" not in (ROOT / name).read_text(), name
