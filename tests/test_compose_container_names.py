"""Container names follow the Compose project, so parallel stacks never collide."""

from __future__ import annotations

import json
import os
import shutil
import subprocess
from pathlib import Path

import pytest

ROOT = Path(__file__).resolve().parents[1]
SECRETS = (
    "LITELLM_MASTER_KEY",
    "LITELLM_SALT_KEY",
    "POSTGRES_PASSWORD",
    "NEO4J_PASSWORD",
    "BHCE_POSTGRES_PASSWORD",
    "BHCE_NEO4J_PASSWORD",
    "BHCE_DEFAULT_ADMIN_PASSWORD",
    "BHCE_JWT_SIGNING_KEY",
)


def _render(project: str, *files: str) -> dict:
    if shutil.which("docker") is None:
        pytest.skip("docker is not installed")
    env = {**os.environ, **{name: "render-only" for name in SECRETS}}
    env.pop("COMPOSE_PROJECT_NAME", None)
    env.pop("COMPOSE_FILE", None)
    args = ["docker", "compose", "-p", project, "--env-file", os.devnull]
    for name in files:
        args += ["-f", str(ROOT / name)]
    result = subprocess.run(
        [*args, "--profile", "*", "config", "--format", "json"],
        cwd=ROOT,
        env=env,
        capture_output=True,
        text=True,
        check=False,
    )
    if result.returncode != 0:
        pytest.skip(f"docker compose config unavailable: {result.stderr.strip()[:200]}")
    return json.loads(result.stdout)


@pytest.mark.parametrize("project", ["decepticon", "decepticon-stack2", "hirbaa-smoke"])
def test_every_container_name_is_scoped_to_the_project(project: str) -> None:
    config = _render(project, "docker-compose.yml", "docker-compose.havoc.yml")
    names = {
        service: spec["container_name"]
        for service, spec in config["services"].items()
        if "container_name" in spec
    }
    assert names, "expected explicit container names"
    for service, name in names.items():
        assert name.startswith(f"{project}-"), (service, name)
    assert names["litellm"] == f"{project}-litellm"


def test_default_project_keeps_existing_container_names() -> None:
    config = _render("decepticon", "docker-compose.yml")
    services = config["services"]
    assert services["litellm"]["container_name"] == "decepticon-litellm"
    assert services["openshell-gateway-init"]["container_name"] == "decepticon-openshell-init"
