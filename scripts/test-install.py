"""Runs install.sh against the archives in dist/, as a person without administrator rights would. First: make release-dryrun."""
import functools
import http.server
import os
import pathlib
import shutil
import subprocess
import tempfile
import threading

ROOT = pathlib.Path(__file__).resolve().parents[1]


class Quiet(http.server.SimpleHTTPRequestHandler):
    def log_message(self, *args):
        pass


def install(home, release, script=(ROOT / "install.sh").read_bytes()):
    handler = functools.partial(Quiet, directory=str(release))
    with http.server.ThreadingHTTPServer(("127.0.0.1", 0), handler) as server:
        threading.Thread(target=server.serve_forever, daemon=True).start()
        env = {"HOME": str(home), "PATH": os.environ["PATH"], "SHARDPILOT_DOWNLOAD_URL": "http://%s:%d" % server.server_address}
        ran = subprocess.run(["sh"], input=script, env=env, capture_output=True, timeout=120)  # as curl … | sh hands it over
        done = subprocess.CompletedProcess(ran.args, ran.returncode, ran.stdout.decode(), ran.stderr.decode())
        server.shutdown()
    return done


def check(name, ok, done):
    if not ok:
        raise SystemExit(f"FAIL {name}\nexit {done.returncode}\n{done.stdout}{done.stderr}")
    print("ok", name)


with tempfile.TemporaryDirectory() as scratch:
    scratch = pathlib.Path(scratch)
    release, home = scratch / "release", scratch / "Jane Doe"
    release.mkdir(), home.mkdir()
    for one in [*ROOT.glob("dist/*.tar.gz"), ROOT / "dist/SHA256SUMS"]:
        shutil.copy(one, release)
    program, sums = home / ".local/bin/shardpilot", (release / "SHA256SUMS").read_text()
    left = lambda: sorted(p.name for p in program.parent.iterdir())

    done = install(home, release)
    version = subprocess.run([program, "version"], capture_output=True, text=True).stdout.strip()
    check("installs into the home", done.returncode == 0 and version and f"{version}, in {program}" in done.stdout and f'"{program}" work connect' in done.stdout, done)
    check("leaves nothing else behind", left() == ["shardpilot"] and [p.name for p in home.iterdir()] == [".local"], done)
    check("installs over it", install(home, release).returncode == 0 and left() == ["shardpilot"], done)

    whole = (ROOT / "install.sh").read_bytes()
    for cut in (len(whole) // 3, whole.rindex(b"main"), len(whole) - 2):
        done = install(home, release, whole[:cut])
        check(f"{cut} of {len(whole)} bytes of the script came: it says so", done.returncode != 0 and "Installed" not in done.stdout, done)
    program.unlink()
    program.mkdir()
    done = install(home, release)
    check("a folder in its place: refused, the folder stays empty", done.returncode != 0 and "is a folder" in done.stderr and not list(program.iterdir()), done)
    program.rmdir()

    program.write_text("the one before")
    (release / "SHA256SUMS").write_text("\n".join("0" * 64 + line[64:] for line in sums.splitlines()))
    done = install(home, release)
    check("another fingerprint: refused, the old one stays", done.returncode != 0 and "not the file of the release" in done.stderr and program.read_text() == "the one before" and left() == ["shardpilot"], done)
    (release / "SHA256SUMS").write_text("")
    done = install(home, release)
    check("no fingerprint: refused", done.returncode != 0 and program.read_text() == "the one before", done)
    (release / "SHA256SUMS").unlink()
    done = install(home, release)
    check("nothing came: refused, and it says what", done.returncode != 0 and "SHA256SUMS did not come" in done.stderr and program.read_text() == "the one before" and left() == ["shardpilot"], done)
