"""Local Windows acceptance. Uses loopback, disposable JSON state and real Inno."""
import json
import os
from pathlib import Path
import socket
import subprocess
import tempfile
import time
from contextlib import ExitStack

ROOT = Path(__file__).resolve().parents[1]


def port():
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        return sock.getsockname()[1]


def main():
    with tempfile.TemporaryDirectory(prefix="vela-win-") as tmp, ExitStack() as stack:
        work = Path(tmp)
        api_port, studio_port = port(), port()
        api = f"http://127.0.0.1:{api_port}"
        product = work / "products" / "demo"
        (product / "profiles").mkdir(parents=True)
        (product / "profiles/qa.json").write_text("{}")
        (product.parent/"source-bindings.json").write_text("{}")
        (work / "settings.json").write_text('{"mode":"demo"}')
        manifest = dict(id="demo", name="Windows Demo", targets=["windows"], profiles=["qa"],
                        versions=["1.0.0"], candidateApprovalRequired=False, workloads=[],
                        targetConfig={"windows":dict(installDir=r"C:\Program Files\VelaDemo",
                            packageName="vela-demo", config=dict(installer="inno"))},
                        components=[dict(id="app", type="binary", required=True,
                                         source=dict(kind="manual-upload", accept=[".exe"])),
                                    dict(id="settings", type="config", required=True,
                                         targetPath="conf/settings.json",
                                         source=dict(kind="manual-upload", accept=[".json"]))])
        (product / "product.json").write_text(json.dumps(manifest))
        env = {k:v for k,v in os.environ.items() if k.upper() in {
            "PATH","PATHEXT","SYSTEMROOT","SYSTEMDRIVE","PROGRAMDATA","TEMP","TMP","USERPROFILE","APPDATA","LOCALAPPDATA",
            "COMSPEC","HOMEDRIVE","HOMEPATH","PROGRAMFILES","PROGRAMFILES(X86)","INNO_SETUP_COMPILER"}}
        env.update(PORT=str(api_port), STORE_DRIVER="json", DATA_DIR=str(work/"data"),
                   PRODUCTS_DIR=str(product.parent), DRY_RUN="true", ARTIFACT_STORE="local",
                   ARTIFACT_ROOT=str(work/"artifacts"), VITE_API_URL=api, PACKAGING_API_URL=api,
                   TEMP=tmp, TMP=tmp, TARGET="windows", STUDIO_URL=f"http://127.0.0.1:{studio_port}", DEMO_DIR=tmp)
        server = ROOT/"conductor/cmd/server/main.go"
        # Bind only to loopback while keeping the production listener unchanged.
        source = server.read_text(encoding="utf8")
        if source.count('addr := ":" + cfg.Port') != 1:
            raise RuntimeError("Cannot isolate the API listener")
        (work/"main.go").write_text(source.replace(
            'addr := ":" + cfg.Port', 'addr := "127.0.0.1:" + cfg.Port'),encoding="utf8")
        overlay = work/"overlay.json"
        overlay.write_text(json.dumps({"Replace":{str(server):str(work/"main.go")}}))
        subprocess.run(["go","build",f"-overlay={overlay}","-o",work/"server.exe","./cmd/server"],
                       cwd=ROOT/"conductor",check=True)
        (work/"demo.go").write_text('package main\nfunc main(){println("Vela Demo")}\n')
        subprocess.run(["go","build","-o",work/"demo.exe",work/"demo.go"],check=True)
        for cmd, cwd, number in [
            ([work/"server.exe"], work, api_port),
            (["node","node_modules/vite/bin/vite.js","--host","127.0.0.1","--port",str(studio_port),"--strictPort"],ROOT/"studio",studio_port)]:
            proc = stack.enter_context(subprocess.Popen(cmd,cwd=cwd,env=env))
            stack.callback(proc.terminate)
            for _ in range(100):
                if proc.poll() is not None:
                    raise RuntimeError("Service stopped")
                try:
                    socket.create_connection(("127.0.0.1",number),.2).close()
                    break
                except OSError:
                    time.sleep(.1)
            else:
                raise TimeoutError(f"Service on port {number} did not start")
        subprocess.run(["node","--experimental-strip-types","tests/windows-local.ts"],
                       cwd=ROOT/"studio",env=env,check=True,timeout=100)


if __name__ == "__main__":
    main()
