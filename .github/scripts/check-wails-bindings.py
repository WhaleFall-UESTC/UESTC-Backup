from pathlib import Path
import difflib
import shutil
import subprocess
import sys
import tempfile


def binding_files(directory):
    # Lines are compared as written: the generator emits a tab on blank lines,
    # and tolerating that difference leaves the committed file unlike what
    # regeneration writes, so every checkout is dirty after `wails dev`.
    return {
        path.relative_to(directory).as_posix(): path.read_text(encoding="utf-8").splitlines(keepends=True)
        for path in directory.rglob("*")
        if path.is_file()
    }


def main():
    client = Path(__file__).resolve().parents[2] / "client"
    bindings = Path("frontend/wailsjs/go")
    with tempfile.TemporaryDirectory(prefix="wails-bindings-") as scratch:
        project = Path(scratch) / "client"
        shutil.copytree(
            client, project,
            ignore=shutil.ignore_patterns("node_modules", "wailsjs", "dist", "build"),
        )
        # Binding generation compiles the Go package with its embedded assets.
        dist = project / "frontend/dist"
        dist.mkdir()
        (dist / ".gitkeep").touch()
        tray_icon = project / "build/windows/icon.ico"
        tray_icon.parent.mkdir(parents=True)
        shutil.copy2(client / "build/windows/icon.ico", tray_icon)
        subprocess.run(["wails", "generate", "module", "-nocolour"], cwd=project, check=True)
        expected = binding_files(client / bindings)
        generated = binding_files(project / bindings)

    if not generated:
        print("Wails did not generate any Go bindings.", file=sys.stderr)
        return 1

    for name in sorted(expected.keys() | generated.keys()):
        if name in expected and name in generated and expected[name] == generated[name]:
            continue
        print(f"Binding mismatch: {name}")
        sys.stdout.writelines(difflib.unified_diff(
            expected.get(name, []), generated.get(name, []),
            fromfile=f"committed/{name}", tofile=f"generated/{name}",
        ))
    if expected != generated:
        print("Run wails generate module in client and commit the updated frontend/wailsjs/go files.")
        return 1
    print("Wails Go bindings are up to date.")
    return 0


if __name__ == "__main__":
    sys.exit(main())
