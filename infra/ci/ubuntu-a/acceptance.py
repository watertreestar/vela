"""Build isolated test ZIPs, using Vela's exact requested identities and existing uploader."""
import json
import os
from pathlib import Path
import re
import tempfile
from zipfile import ZipFile

import component_output_cli as cli


def main(env):
    request = env["VELA_COMPONENT_REQUEST_ID"]
    if (env["CI_PROJECT_ID"] != "1" or env["CI_COMMIT_BRANCH"] != "vela-mvp-acceptance" or
            env["CI_COMMIT_REF_PROTECTED"] != "true" or not re.fullmatch(r"cr-[0-9a-f]{12}", request) or
            env["VELA_COMPONENT_OUTPUT_PREFIX"] != f"requests/{request}/"):
        raise ValueError("Unexpected acceptance project, branch or request prefix")
    expected = cli.expected_identities(env["VELA_COMPONENT_OUTPUTS"])
    args = ["--backend", "s3", "--endpoint", "http://vela-ci-input:8080",
            "--region", "us-east-1", "--bucket", "vela-collab-inputs"]
    with tempfile.TemporaryDirectory() as directory:
        for index, (component, version, platform) in enumerate(sorted(expected)):
            if component not in ("api", "web") or platform != "linux/amd64":
                raise ValueError("This isolated project builds only api/web for linux/amd64")
            output = Path(directory) / f"{component}-{index}.zip"
            with ZipFile(output, "x") as archive:
                archive.write(cli.__file__, "component_output_cli.py")
                archive.writestr("acceptance.json", json.dumps({
                    "component": component, "version": version, "platform": platform,
                    "request": request, "commit": env["CI_COMMIT_SHA"],
                }))
            args.extend(["--output", component, version, platform, str(output)])
        return cli.main(args)


if __name__ == "__main__":
    raise SystemExit(main(os.environ))
