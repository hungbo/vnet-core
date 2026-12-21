#!/usr/bin/env python3
"""Thử tự cập nhật máy chủ trên Windows THẬT: bộ cài, dịch vụ, tác vụ theo lịch, thay exe, quay lui, tắt ngang.

CHỈ chạy trên máy dùng một lần (GitHub Actions, máy ảo): nó cài VNET vào C:\\VNET, giết tiến trình và xoá tác vụ.
Job `server-update-test` trong .github/workflows/release.yml gọi nó khi đẩy nhánh ci/**.

    python scripts/test-server-update-windows.py --setup <bộ cài mới> --old-setup <bộ cài bản đang phát hành> --bin <thư mục exe thử>

Thư mục exe thử có: v1.exe, v2.exe (máy chủ thật, bản 99.0.1 và 99.0.2, dựng với khoá và nguồn thử), chet.exe (99.0.3, tắt ngay),
treo.exe (99.0.4, không bao giờ trả lời), khoa và khoa.pub.
"""
import argparse, hashlib, http.server, json, os, re, shutil, subprocess, sys, threading, time, traceback, urllib.error, urllib.request, zipfile

ROOT = r"C:\VNET"
EXE = ROOT + r"\vnet-server.exe"
STATE = ROOT + r"\update\state.json"
TASK = "VNET Server Update"
PORT = 20800
FEED_PORT = 21990  # khớp -X serverupdate.testFeed lúc dựng
FEED = os.path.abspath("feed-thu")
failures = []
PHASES = ["ready", "swapping", "verifying", "rolling_back", "done", "rolled_back", "failed"]  # thứ tự của serverupdate/state.go


def pipe_timeout():
    """Windows chờ một dịch vụ không trả lời bao lâu (giây) rồi mới báo lỗi: mặc định 30, máy GitHub đặt 120."""
    import winreg
    try:
        with winreg.OpenKey(winreg.HKEY_LOCAL_MACHINE, r"SYSTEM\CurrentControlSet\Control") as k:
            return winreg.QueryValueEx(k, "ServicesPipeTimeout")[0] / 1000
    except OSError:
        return 30


def run(*args, ok=True, timeout=600):
    p = subprocess.run(args, capture_output=True, text=True, errors="replace", timeout=timeout)
    if ok and p.returncode != 0:
        raise RuntimeError(f"{args} → {p.returncode}\n{p.stdout}\n{p.stderr}")
    return p


def check(cond, what):
    print(("   ok    " if cond else "   HỎNG  ") + what, flush=True)
    if not cond:
        failures.append(what)


# ---------------------------------------------------------------- GitHub giả
class Feed(http.server.SimpleHTTPRequestHandler):
    def __init__(self, *a, **k):
        super().__init__(*a, directory=FEED, **k)

    def do_GET(self):
        if self.path.split("?")[0] != "/releases":
            return super().do_GET()
        base = f"http://127.0.0.1:{FEED_PORT}"
        body = json.dumps([{"tag_name": d, "draft": False,
                            "assets": [{"name": f, "browser_download_url": f"{base}/{d}/{f}"} for f in os.listdir(os.path.join(FEED, d))]}
                           for d in os.listdir(FEED)]).encode()
        self.send_response(200)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, *a):
        pass


def publish(version, exe, key, tamper=False):
    """Chỉ để lại đúng một Release, ký bằng ssh-keygen như cmd/ky-phat-hanh."""
    shutil.rmtree(FEED, ignore_errors=True)
    d = os.path.join(FEED, "server-" + version)
    os.makedirs(d)
    pkg = os.path.join(d, f"vnet-server-{version}.zip")
    with zipfile.ZipFile(pkg, "w", zipfile.ZIP_DEFLATED, compresslevel=1) as z:
        z.write(exe, "vnet-server.exe")
    sha = lambda p: hashlib.sha256(open(p, "rb").read()).hexdigest()
    m = {"v": 1, "version": version, "file": os.path.basename(pkg), "size": os.path.getsize(pkg), "sha256": sha(pkg), "exe_sha256": sha(exe),
         "min_from": "99.0.0", "notes": "- Thử", "signed_at": "2026-12-21T01:00:00Z"}
    mp = os.path.join(d, "update.json")
    with open(mp, "w", encoding="utf-8", newline="\n") as f:
        json.dump(m, f, ensure_ascii=False)
    run("ssh-keygen", "-q", "-Y", "sign", "-n", "vnet-server-update", "-f", key, mp)
    if tamper:
        b = bytearray(open(pkg, "rb").read())
        b[5000] ^= 1
        open(pkg, "wb").write(b)


# ---------------------------------------------------------------- máy chủ
opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))


def api(method, path, body=None, token=None, timeout=10):
    req = urllib.request.Request(f"http://127.0.0.1:{PORT}{path}", method=method, data=None if body is None else json.dumps(body).encode(),
                                 headers={"Content-Type": "application/json"})
    if token:
        req.add_header("Authorization", "Bearer " + token)
    try:
        return json.load(opener.open(req, timeout=timeout))
    except urllib.error.HTTPError as e:
        return json.load(e)


def health():
    try:
        return api("GET", "/api/health", timeout=2)["data"]
    except Exception:
        return {}


def wait_for(fn, seconds, what):
    end = time.time() + seconds
    while time.time() < end:
        v = fn()
        if v:
            return v
        time.sleep(0.2)
    raise RuntimeError(f"quá {seconds} giây: {what}")


def login():
    text = open(ROOT + r"\data\initial-admin-password.txt", encoding="ascii", errors="ignore").read()
    d = api("POST", "/api/auth/login", {"username": "admin", "password": re.search(r"admin\s*:\s*(\S+)", text).group(1)})["data"]
    return d.get("token") or d["access_token"]


def service_pid():
    m = re.search(r"PID\s*:\s*(\d+)", run("sc.exe", "queryex", "VNETServer").stdout)
    return int(m.group(1)) if m else 0


def stop_service():
    run("powershell", "-NoProfile", "-Command", "Stop-Service VNETServer -Force")


def start_service():
    run("powershell", "-NoProfile", "-Command", "Start-Service VNETServer")


def task_exists():
    return run("schtasks", "/Query", "/TN", TASK, ok=False).returncode == 0


def state():
    try:
        return json.load(open(STATE, encoding="utf-8"))
    except Exception:
        return {}


def final():
    s = state()
    return s if s.get("phase") in ("done", "rolled_back", "failed") and health() else None


class Downtime(threading.Thread):
    """Đo quãng dài nhất mà máy chủ không trả lời."""

    def __init__(self):
        super().__init__(daemon=True)
        self.stop, self.longest = False, 0.0

    def run(self):
        down = None
        while not self.stop:
            if health():
                if down:
                    self.longest = max(self.longest, time.time() - down)
                down = None
            elif down is None:
                down = time.time()
            time.sleep(0.1)


def start_update(version, token):
    a = api("POST", "/api/server-update/check", {}, token, 30)["data"]["available"]
    assert a and a["version"] == version, f"không thấy bản {version}: {a}"
    r = api("POST", "/api/server-update/install", {"version": version}, token)
    assert r["code"] == 0, r


def update(version, token, seconds=180):
    meter = Downtime()
    meter.start()
    start_update(version, token)

    def done():
        try:
            s = api("GET", "/api/server-update", token=token, timeout=2)["data"]
        except Exception:
            return None
        j = s["job"]
        return s if not j or j["phase"] == "failed" else None

    s = wait_for(done, seconds, f"cập nhật lên {version}")
    meter.stop = True
    meter.join()
    print(f"         gián đoạn dài nhất {meter.longest:.1f} giây", flush=True)
    time.sleep(2)
    return s, meter.longest


def installed_version():
    import winreg
    with winreg.OpenKey(winreg.HKEY_LOCAL_MACHINE, r"SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\VNETServer") as k:
        return winreg.QueryValueEx(k, "DisplayVersion")[0]


def swap_by_hand(exe):
    stop_service()
    shutil.copyfile(exe, EXE)
    start_service()
    return wait_for(health, 60, "máy chủ lên lại")


def power_cut():
    """Giết cả trình cập nhật lẫn máy chủ, rồi chạy tác vụ như Windows làm lúc bật máy."""
    run("taskkill", "/F", "/IM", "vnet-updater.exe", ok=False)
    run("taskkill", "/F", "/IM", "vnet-server.exe", ok=False)
    time.sleep(1)
    if task_exists():
        run("schtasks", "/Run", "/TN", TASK)


# ---------------------------------------------------------------- các ca
def scenario(name, fn):
    print(f"\n== {name}", flush=True)
    try:
        fn()
    except Exception:
        traceback.print_exc()
        failures.append(name)


def main():
    p = argparse.ArgumentParser()
    p.add_argument("--setup", required=True)
    p.add_argument("--old-setup", required=True)
    p.add_argument("--bin", required=True)
    a = p.parse_args()
    b = lambda n: os.path.join(os.path.abspath(a.bin), n)
    key, old_exe = b("khoa"), b("cu.exe")
    # OpenSSH của Windows bỏ qua khoá riêng mà người khác đọc được ("UNPROTECTED PRIVATE KEY FILE"). Khoá thử do
    # ssh-keygen của Git Bash tạo nên mang quyền thừa kế từ thư mục, trong đó có nhóm Users: chỉ để lại người đang chạy.
    run("icacls", key, "/inheritance:r", "/grant:r", os.environ["USERNAME"] + ":F")
    os.makedirs(FEED, exist_ok=True)
    threading.Thread(target=http.server.ThreadingHTTPServer(("127.0.0.1", FEED_PORT), Feed).serve_forever, daemon=True).start()

    def hand_install():
        run(a.old_setup, "/S", timeout=900)
        check(bool(wait_for(health, 60, "bản cũ lên")), "bộ cài bản đang phát hành chạy được")
        r = api("POST", "/api/categories", {"name": "Danh mục thử nâng cấp"}, login())
        check(r["code"] == 0, f"tạo dữ liệu trước khi nâng cấp ({r['message']})")
        shutil.copyfile(EXE, old_exe)
        run(a.setup, "/S", timeout=900)
        h = wait_for(health, 60, "bản mới lên")
        check(h.get("schema") == "ok", f"cài đè xong, database đúng cấu trúc ({h})")
        check("Danh mục thử nâng cấp" in json.dumps(api("GET", "/api/categories", token=login()), ensure_ascii=False), "dữ liệu cũ còn nguyên")

    scenario("Cài tay lần cuối: cài đè bản mới lên bản đang phát hành", hand_install)

    def old_on_new():
        check(bool(swap_by_hand(old_exe)), "exe bản trước chạy được trên database đã nâng")

    scenario("Bản trước chạy trên database bản mới đã nâng", old_on_new)

    swap_by_hand(b("v1.exe"))
    token = login()

    def good():
        publish("99.0.2", b("v2.exe"), key)
        s, down = update("99.0.2", token)
        check(s["last"] and s["last"]["result"] == "done", f"kết quả: {s['last']} {s['job']}")
        check(health().get("version") == "99.0.2", "đang chạy 99.0.2")
        check(installed_version() == "99.0.2", "số bản ở mục gỡ cài đặt của Windows")
        check(os.path.exists(EXE + ".bak-99.0.1"), "giữ bản cũ ở .bak-99.0.1")
        check(not task_exists(), "tác vụ đã tự xoá")
        check(down < 30, f"gián đoạn {down:.1f} giây")
        rows = json.dumps(api("GET", "/api/backups", token=token), ensure_ascii=False)
        check("Trước khi cập nhật máy chủ lên 99.0.2" in rows, "có bản sao lưu database")

    scenario("Bản tốt", good)

    def back_to(version, limit):
        s, down = update(version, token)
        check(s["last"] and s["last"]["result"] == "rolled_back", f"kết quả: {s['last']} {s['job']}")
        check(health().get("version") == "99.0.2", "đã về 99.0.2")
        check(down < limit, f"gián đoạn {down:.1f} giây, giới hạn {limit}")
        check(not task_exists(), "tác vụ đã tự xoá")

    scenario("Bản tắt ngay sau khi bật", lambda: (publish("99.0.3", b("chet.exe"), key), back_to("99.0.3", 40)))
    # Bản treo làm Windows chờ hết ServicesPipeTimeout rồi mới chịu báo lỗi; phần còn lại (dừng, trả bản cũ) tối đa 70 giây.
    treo_max = pipe_timeout() + 70
    scenario(f"Bản treo, không bao giờ trả lời (Windows chờ dịch vụ {pipe_timeout():.0f} giây)", lambda: (publish("99.0.4", b("treo.exe"), key), back_to("99.0.4", treo_max)))

    def tampered():
        publish("99.0.5", b("v1.exe"), key, tamper=True)
        pid = service_pid()
        s, down = update("99.0.5", token)
        check(s["job"] and "SHA-256" in s["job"]["error"], f"bị từ chối: {s['job']}")
        check(service_pid() == pid and down == 0, "máy chủ không hề bị dừng")

    scenario("Zip bị tráo sau khi ký", tampered)

    def cut(exe, version, phase, delay):
        swap_by_hand(b("v1.exe"))
        shutil.rmtree(ROOT + r"\update", ignore_errors=True)
        t = login()
        publish(version, b(exe), key)
        start_update(version, t)
        # Chờ tới bước này HOẶC một bước sau nó: chet.exe chết ngay khi bật nên bước verifying chỉ dài vài mili giây,
        # ngắn hơn nhịp hỏi 0,2 giây. Khi đó điện bị cắt ở bước kế tiếp (rolling_back), vẫn là một kịch bản đáng thử.
        sau = PHASES[PHASES.index(phase):]
        wait_for(lambda: state().get("phase") in sau, 120, f"tới bước {phase}")
        time.sleep(delay)
        at = state().get("phase")
        power_cut()
        s = wait_for(final, 300, "có kết quả sau khi bật lại")
        want = {"v2.exe": ("99.0.2", "done")}.get(exe, ("99.0.1", "rolled_back"))
        # Tắt quá sớm thì lượt này có thể bị bỏ mà chưa thay gì: vẫn đúng, miễn là bản cũ đang chạy.
        got = (health().get("version"), s["phase"])
        check(got == want or got == ("99.0.1", "rolled_back") or (got[0] == "99.0.1" and not s.get("touched")), f"{exe} tắt ở [{at}] +{delay}s → {got}")
        time.sleep(2)
        check(not task_exists(), "tác vụ đã tự xoá")

    for exe, version in (("v2.exe", "99.0.2"), ("chet.exe", "99.0.3"), ("treo.exe", "99.0.4")):
        for phase, delay in (("swapping", 0), ("swapping", 0.5), ("verifying", 0), ("verifying", 1)):
            scenario(f"Mất điện: {exe} ở bước {phase} +{delay}s", lambda e=exe, v=version, ph=phase, d=delay: cut(e, v, ph, d))

    print("\n== update.log")
    try:
        print(open(ROOT + r"\logs\update.log", encoding="utf-8", errors="replace").read()[-6000:])
    except FileNotFoundError:
        print("(chưa có: chưa lượt cập nhật nào chạy)")
    if failures:
        print("\nHỎNG:\n  " + "\n  ".join(failures))
        sys.exit(1)
    print("\nTất cả đạt.")


if __name__ == "__main__":
    if os.name != "nt":
        sys.exit("chỉ chạy trên Windows")
    sys.stdout.reconfigure(encoding="utf-8")
    main()
