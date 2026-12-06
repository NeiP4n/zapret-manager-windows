import json, shutil, os
REG = r"C:\Users\Isako\bin\mcp-wrappers\servers.json"
MCPM = r"C:\Users\Isako\.config\mcpm\servers.json"
for p, bak in [(REG, REG + ".bak-mcp2"), (MCPM, MCPM + ".bak-gopls")]:
    if not os.path.exists(bak):
        shutil.copyfile(p, bak)
        print("backup:", bak)
d = json.load(open(REG, encoding="utf-8-sig"))
d["servers"]["golangci-lint"] = {"exe": r"C:\Users\Isako\bin\golangci-lint-mcp.cmd"}
d["servers"]["gitleaks"] = {"exe": r"C:\Users\Isako\bin\gitleaks.exe"}
d["servers"]["biome"] = {"exe": r"C:\Users\Isako\bin\biome-mcp.cmd"}
json.dump(d, open(REG, "w", encoding="utf-8-sig"), indent=4)
print("REG servers:", sorted(d["servers"].keys()))
m = json.load(open(MCPM, encoding="utf-8-sig"))
m["gopls"] = {"name": "gopls", "profile_tags": ["zapret"], "enabled": None,
    "command": r"C:\Users\Isako\go\bin\gopls.exe", "args": ["mcp"], "env": {},
    "cwd": r"C:\Users\Isako\OneDrive\Desktop\NeiPan\zapret-manager-windows"}
json.dump(m, open(MCPM, "w", encoding="utf-8"), indent=2)
print("MCPM servers:", sorted(m.keys()))
print("EDIT-OK")
