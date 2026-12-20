"""End-to-end verification for ts_binary(dev=True) and ts_bundle(dev=True) hot reload."""

import os
import pathlib
import re
import shutil
import subprocess
import sys
import tempfile
import time
import urllib.request


def wait_for_pattern(proc, pattern, timeout=15.0):
    deadline = time.time() + timeout
    lines = []
    while time.time() < deadline:
        line = proc.stdout.readline()
        if not line:
            if proc.poll() is not None:
                break
            time.sleep(0.05)
            continue
        lines.append(line.rstrip())
        m = re.search(pattern, line)
        if m:
            return m, lines
    raise RuntimeError(
        f"Timed out waiting for {pattern!r}. Exit={proc.poll()} Output:\n"
        + "\n".join(lines)
    )


def wait_for_http_body(url, expected, timeout=10.0):
    deadline = time.time() + timeout
    last = ""
    while time.time() < deadline:
        try:
            body = urllib.request.urlopen(url, timeout=2).read().decode()
            last = body
            if expected in body:
                return body
        except Exception as err:
            last = repr(err)
        time.sleep(0.1)
    raise AssertionError(f"Expected {expected!r} from {url}, last got: {last!r}")


def fetch_bundle_js(base_url):
    html = urllib.request.urlopen(base_url + "/", timeout=5).read().decode()
    m = re.search(r'src="([^"]+\.js)"', html)
    if not m:
        raise AssertionError(f"No bundled <script src=...> found in HTML:\n{html}")
    src = m.group(1)
    js_url = base_url + src if src.startswith("/") else base_url + "/" + src
    js = urllib.request.urlopen(js_url, timeout=5).read().decode()
    return html, js


def wait_for_bundle_js(base_url, expected, timeout=10.0):
    deadline = time.time() + timeout
    last = ""
    while time.time() < deadline:
        try:
            _, js = fetch_bundle_js(base_url)
            last = js[:300]
            if expected in js:
                return js
        except Exception as err:
            last = repr(err)
        time.sleep(0.15)
    raise AssertionError(
        f"Expected {expected!r} in bundled JS from {base_url}, last snippet: {last!r}"
    )


def verify_launcher(path, expected_env_suffix):
    assert os.path.isfile(path), f"launcher missing: {path}"
    assert os.access(path, os.X_OK), f"launcher not executable: {path}"
    content = pathlib.Path(path).read_text()
    assert "#!/bin/sh" in content, "launcher missing POSIX shebang"
    assert "dev run" in content, "launcher missing 'dev run'"
    assert expected_env_suffix in content, f"launcher missing {expected_env_suffix}"
    assert "resolve_path 'plz-out/" in content, f"launcher must use repo-relative plz-out paths:\n{content}"
    assert "/home/" not in content and "/Users/" not in content, f"launcher leaks host path:\n{content}"


def main():
    please_ts = os.path.abspath(os.environ["DATA_PLEASE_TS"])
    bun = os.path.abspath(os.environ["TOOLS_BUN"])
    server_env = os.path.abspath(os.environ["DATA_SERVER_ENV"])
    web_env = os.path.abspath(os.environ["DATA_WEB_ENV"])
    auto_web_env = os.path.abspath(os.environ["DATA_AUTO_WEB_ENV"])

    verify_launcher(os.environ["DATA_SERVER_DEV"], "server_dev_env")
    verify_launcher(os.environ["DATA_WEB_DEV"], "web_dev_env")
    verify_launcher(os.environ["DATA_AUTO_WEB_DEV"], "auto_web_dev_env")

    with tempfile.TemporaryDirectory(prefix="ts-dev-e2e-") as tmp_root:
        pkg_dir = pathlib.Path(tmp_root) / "test" / "ts" / "dev"
        pkg_dir.mkdir(parents=True)
        for name in ("greeting.ts", "server.ts", "client.ts", "index.html"):
            shutil.copy2(os.path.join("test/ts/dev", name), pkg_dir / name)

        greeting_file = pkg_dir / "greeting.ts"

        # 1. ts_binary companion dev target: live bun --hot reload of a ts_library + npm dep
        proc = subprocess.Popen(
            [please_ts, "dev", "run", "--root", tmp_root, "--env", server_env, "--bun", bun],
            stdout=subprocess.PIPE,
            stderr=subprocess.STDOUT,
            text=True,
        )
        try:
            m, _ = wait_for_pattern(proc, r"PORT=(\d+)")
            port = int(m.group(1))
            wait_for_http_body(f"http://127.0.0.1:{port}/", "hello-v1:btn active")

            greeting_file.write_text('export function greeting(): string {\n  return "hello-v2";\n}\n')
            wait_for_http_body(f"http://127.0.0.1:{port}/", "hello-v2:btn active")
        finally:
            proc.terminate()
            proc.wait(timeout=5)

        # 2. ts_bundle companion dev target with custom dev_html: live HMR dev server
        proc = subprocess.Popen(
            [
                please_ts,
                "dev",
                "run",
                "--root",
                tmp_root,
                "--env",
                web_env,
                "--bun",
                bun,
                "--",
                "--port=0",
                "--no-clear-screen",
            ],
            stdout=subprocess.PIPE,
            stderr=subprocess.STDOUT,
            text=True,
        )
        try:
            m, _ = wait_for_pattern(proc, r"(http://[^\s]+)")
            base_url = m.group(1).rstrip("/")
            html, js = fetch_bundle_js(base_url)
            assert "Custom Dev HTML" in html, f"custom HTML not served:\n{html}"
            assert "hello-v2" in js and "clsx" in js.lower() or "active" in js

            greeting_file.write_text('export function greeting(): string {\n  return "hello-v3";\n}\n')
            wait_for_bundle_js(base_url, "hello-v3")
        finally:
            proc.terminate()
            proc.wait(timeout=5)

        # 3. ts_bundle companion dev target without dev_html: auto-generated HTML HMR server
        proc = subprocess.Popen(
            [
                please_ts,
                "dev",
                "run",
                "--root",
                tmp_root,
                "--env",
                auto_web_env,
                "--bun",
                bun,
                "--",
                "--port=0",
                "--no-clear-screen",
            ],
            stdout=subprocess.PIPE,
            stderr=subprocess.STDOUT,
            text=True,
        )
        try:
            m, _ = wait_for_pattern(proc, r"(http://[^\s]+)")
            base_url = m.group(1).rstrip("/")
            html, js = fetch_bundle_js(base_url)
            assert "Please TS Dev Server" in html, f"generated HTML not served:\n{html}"
            assert "hello-v3" in js
        finally:
            proc.terminate()
            proc.wait(timeout=5)

    print("All ts_binary and ts_bundle companion dev hot-reload checks passed.")


if __name__ == "__main__":
    sys.exit(main())
