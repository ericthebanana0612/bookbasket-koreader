#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"
root="$PWD"
version=0.7.0-beta.3
mkdir -p "$root/dist"
work="$(mktemp -d "$root/dist/.stage.XXXXXX")"
trap 'rm -rf "$work"' EXIT
pkg="$work/bookbasket.koplugin"
mkdir -p "$pkg/bin" "$pkg/THIRD-PARTY-LICENSES"
echo "=== Testing clean plugin source ==="
go test -mod=readonly ./...
echo "=== Building ARMv7 Kindle binary ==="
export CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=7
go build -mod=readonly -trimpath -buildvcs=false -ldflags="-s -w" -o "$pkg/bin/bookbasket" ./cmd/koreader
chmod 755 "$pkg/bin/bookbasket"
cp bookbasket.koplugin/{main.lua,backend.lua,_meta.lua,bookbasket.svg} "$pkg/"
cp LICENSE "$pkg/"
sed 's|src="bookbasket.koplugin/bookbasket.svg"|src="bookbasket.svg"|' README.md > "$pkg/README.md"
echo "=== Collecting compiled dependency licence notices ==="
go list -mod=readonly -deps -f '{{if .Module}}{{if not .Module.Main}}{{.Module.Path}}|{{.Module.Version}}|{{.Module.Dir}}{{end}}{{end}}' ./cmd/koreader | sort -u > "$work/modules.txt"
goroot="$(go env GOROOT)"
if [ ! -s "$goroot/LICENSE" ]; then
    goroot="$root/release-notices/go/$(go env GOVERSION)"
fi
python - "$work/modules.txt" "$pkg/THIRD-PARTY-LICENSES" "$goroot" <<'PY_LICENSES'
from pathlib import Path
import shutil,sys,re
mods,output,goroot=Path(sys.argv[1]),Path(sys.argv[2]),Path(sys.argv[3])
index=[]
for line in mods.read_text().splitlines():
    if not line: continue
    module,version,directory=line.split("|",2)
    source=Path(directory)
    if not directory or not source.is_dir(): raise SystemExit("Missing module source: "+module)
    target=output/re.sub(r"[^A-Za-z0-9._-]","_",module+"@"+version)
    count=0
    for p in source.rglob("*"):
        if not p.is_file() or p.is_symlink(): continue
        if not p.name.upper().startswith(("LICENSE","LICENCE","COPYING","NOTICE","COPYRIGHT","PATENTS","UNLICENSE")): continue
        dest=target/p.relative_to(source)
        dest.parent.mkdir(parents=True,exist_ok=True)
        shutil.copyfile(p,dest)
        count+=1
    if count==0: raise SystemExit("Licence notice missing; review before release: "+module)
    index.append(f"{module} {version}: {target.name} ({count} files)")
for n in ("LICENSE","PATENTS"):
    p=goroot/n
    if p.is_file():
        target=output/"Go"
        target.mkdir(exist_ok=True)
        shutil.copyfile(p,target/n)
if not (output/"Go/LICENSE").is_file(): raise SystemExit("Go licence missing")
(output/"INDEX.txt").write_text("Compiled dependency notices — review before publication\n\n"+"\n".join(index)+"\n",encoding="utf-8")
PY_LICENSES
echo "=== Packaging release ZIP ==="
python - "$pkg" "$root/dist" "$version" <<'PY_ZIP'
import hashlib,sys,zipfile
from pathlib import Path
pkg,dist,version=Path(sys.argv[1]),Path(sys.argv[2]),sys.argv[3]
archive=dist/"bookbasket.koplugin.zip"
temporary=dist/".bookbasket.koplugin.zip.tmp"
with zipfile.ZipFile(temporary,"w",compression=zipfile.ZIP_DEFLATED,compresslevel=9) as z:
    for f in sorted(pkg.rglob("*")):
        if f.is_file(): z.write(f,pkg.name+"/"+f.relative_to(pkg).as_posix())
with zipfile.ZipFile(temporary) as z:
    if z.testzip() is not None: raise SystemExit("ZIP CRC check failed")
    names=set(z.namelist())
    required={pkg.name+"/"+n for n in ("main.lua","backend.lua","_meta.lua","bookbasket.svg","bin/bookbasket","LICENSE","README.md","THIRD-PARTY-LICENSES/INDEX.txt")}
    assert required <= names, required-names
    for n in names:
        assert n.startswith(pkg.name+"/") and ".." not in Path(n).parts,n
        assert not n.lower().endswith((".epub",".mobi",".pdf",".json",".log")),n
    assert (z.getinfo(pkg.name+"/bin/bookbasket").external_attr>>16)&0o111,"binary not executable"
temporary.replace(archive)
digest=hashlib.sha256(archive.read_bytes()).hexdigest()
(dist/"SHA256SUMS").write_text(digest+"  "+archive.name+"\n")
print(f"{version}: {archive}\nSHA-256: {digest}")
PY_ZIP
