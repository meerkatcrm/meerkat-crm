"""Fill the dev stage with made-up data. Safe to run again.

Runs inside the compose network (`make stage-seed`); standard library only.
"""
import base64
import datetime
import http.cookiejar
import json
import os
import struct
import time
import urllib.error
import urllib.request
import uuid
import zlib

USER = os.environ["STAGE_USER"]
PASSWORD = os.environ["STAGE_PASSWORD"]
MEERKAT = "http://meerkat:8080/api/v1"
BAIKAL = "http://baikal/dav.php"
IMMICH = "http://immich:2283"
TODAY = datetime.date.today()

opener = urllib.request.build_opener(
    urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar())
)


def api(method, path, body=None):
    request = urllib.request.Request(
        MEERKAT + path,
        data=None if body is None else json.dumps(body).encode(),
        method=method,
        headers={"Content-Type": "application/json"},
    )
    try:
        with opener.open(request, timeout=30) as response:
            return response.status, json.loads(response.read() or "null")
    except urllib.error.HTTPError as error:
        return error.code, error.read().decode()


def must(method, path, body=None):
    status, result = api(method, path, body)
    if status >= 300:
        raise SystemExit(f"{method} {path} failed with {status}: {result}")
    return result


def dav_put(path, content_type, body):
    token = base64.b64encode(f"{USER}:{PASSWORD}".encode()).decode()
    request = urllib.request.Request(
        f"{BAIKAL}/{path}",
        data=body.replace("\n", "\r\n").encode(),
        method="PUT",
        headers={"Content-Type": content_type, "Authorization": f"Basic {token}"},
    )
    urllib.request.urlopen(request, timeout=30).close()


def seed_baikal():
    for uid, first, last in (("stage-card-1", "Berta", "Baikal"), ("stage-card-2", "Bruno", "Baikal")):
        dav_put(
            f"addressbooks/{USER}/default/{uid}.vcf",
            "text/vcard; charset=utf-8",
            f"""BEGIN:VCARD
VERSION:3.0
UID:{uid}
FN:{first} {last}
N:{last};{first};;;
EMAIL:{first.lower()}@example.com
END:VCARD
""",
        )
    day = (TODAY - datetime.timedelta(days=3)).strftime("%Y%m%d")
    dav_put(
        f"calendars/{USER}/default/stage-event-1.ics",
        "text/calendar; charset=utf-8",
        f"""BEGIN:VCALENDAR
VERSION:2.0
PRODID:-//meerkat//dev-stage//EN
BEGIN:VEVENT
UID:stage-event-1
DTSTAMP:{day}T100000Z
DTSTART:{day}T100000Z
DTEND:{day}T110000Z
SUMMARY:Coffee with Berta Baikal
END:VEVENT
END:VCALENDAR
""",
    )


def immich(method, path, body=None, token=None, content_type="application/json"):
    data = body if isinstance(body, bytes) or body is None else json.dumps(body).encode()
    headers = {"Content-Type": content_type, "Accept": "application/json"}
    if token:
        headers["Authorization"] = f"Bearer {token}"
    request = urllib.request.Request(f"{IMMICH}/api{path}", data=data, method=method, headers=headers)
    try:
        with urllib.request.urlopen(request, timeout=30) as response:
            raw = response.read()
            return response.status, json.loads(raw) if raw[:1] in (b"{", b"[") else raw
    except urllib.error.HTTPError as error:
        return error.code, error.read().decode(errors="replace")


def portrait(shade):
    """A 480x480 PNG of a drawn face: Immich needs a picture to cut a person's thumbnail from."""
    size, rows = 480, []
    for y in range(size):
        row = bytearray([0])
        for x in range(size):
            dx, dy = x - 240, y - 240
            if (abs(dx) - 60) ** 2 + (dy + 40) ** 2 < 400 or (140 ** 2 < dx * dx + dy * dy < 150 ** 2 and dy > 60):
                row += bytes((40, 40, 40))  # eyes and mouth
            elif dx * dx + dy * dy < 190 ** 2:
                row += bytes((250, 215, 170))
            else:
                row += bytes(shade)
        rows.append(bytes(row))

    def chunk(kind, data):
        return struct.pack(">I", len(data)) + kind + data + struct.pack(">I", zlib.crc32(kind + data))

    header = struct.pack(">IIBBBBB", size, size, 8, 2, 0, 0, 0)
    return b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", header) + chunk(b"IDAT", zlib.compress(b"".join(rows))) + chunk(b"IEND", b"")


def seed_immich():
    """Creates Immich's admin and four people with a face each. Returns a function that
    makes an API key for Meerkat."""
    email = f"{USER}@stage.test"
    immich("POST", "/auth/admin-sign-up", {"email": email, "name": USER, "password": PASSWORD})
    status, login = immich("POST", "/auth/login", {"email": email, "password": PASSWORD})
    if status >= 300:
        raise SystemExit(f"Immich login failed with {status}: {login}")
    token = login["accessToken"]

    def must_immich(method, path, body=None, content_type="application/json"):
        status, result = immich(method, path, body, token, content_type)
        if status >= 300:
            raise SystemExit(f"Immich {method} {path} failed with {status}: {result}")
        return result

    def new_key():
        permissions = ["person.read", "person.update", "asset.read", "asset.view"]
        return must_immich("POST", "/api-keys", {"name": "Meerkat", "permissions": permissions})["secret"]

    if must_immich("GET", "/people")["people"]:
        return new_key

    config = must_immich("GET", "/system-config")
    # The address browsers use: Meerkat links to it. No machine-learning container runs.
    config["server"]["externalDomain"] = os.environ["IMMICH_URL"]
    config["machineLearning"]["enabled"] = False
    must_immich("PUT", "/system-config", config)
    must_immich("POST", "/system-metadata/admin-onboarding", {"isOnboarded": True})

    # Mira has a birthday in Meerkat only, Milo in Immich only; Ida is in Immich only.
    people = []
    for name, birthday, shade in (
        ("Mira Meerkat", None, (200, 90, 90)),
        ("Milo Meerkat", "1988-03-14", (90, 140, 200)),
        ("Bruno Baikal", None, (110, 170, 110)),
        ("Ida Immich", "1975-11-02", (170, 130, 200)),
    ):
        boundary = uuid.uuid4().hex
        now = datetime.datetime.now(datetime.timezone.utc).strftime("%Y-%m-%dT%H:%M:%S.000Z")
        form = b""
        for field in ("fileCreatedAt", "fileModifiedAt"):
            form += f'--{boundary}\r\nContent-Disposition: form-data; name="{field}"\r\n\r\n{now}\r\n'.encode()
        form += (f'--{boundary}\r\nContent-Disposition: form-data; name="assetData"; filename="{name}.png"\r\n'
                 "Content-Type: image/png\r\n\r\n").encode() + portrait(shade) + f"\r\n--{boundary}--\r\n".encode()
        asset = must_immich("POST", "/assets", form, f"multipart/form-data; boundary={boundary}")["id"]
        person = must_immich("POST", "/people", {"name": name, "birthDate": birthday})["id"]
        people.append((person, asset))

    # A face can be tagged once Immich has made the asset's preview; then the face
    # becomes the person's picture.
    for person, asset in people:
        face = {"assetId": asset, "personId": person, "x": 50, "y": 50, "width": 380, "height": 380,
                "imageWidth": 480, "imageHeight": 480}
        for _ in range(60):
            if immich("POST", "/faces", face, token)[0] < 300:
                break
            time.sleep(1)
        else:
            raise SystemExit("Immich did not accept a face within 60 seconds")
        must_immich("PATCH", f"/people/{person}", {"featureFaceAssetId": asset})
    for person, _ in people:
        for _ in range(60):
            if immich("GET", f"/people/{person}/thumbnail", token=token)[0] == 200:
                break
            time.sleep(1)
        else:
            raise SystemExit("Immich made no person thumbnail within 60 seconds")

    return new_key


def seed_meerkat(new_immich_key):
    # Fails harmlessly once the user exists. The first user becomes admin.
    registration = api("POST", "/register", {"username": USER, "email": f"{USER}@stage.test", "password": PASSWORD})
    status, result = api("POST", "/login", {"identifier": USER, "password": PASSWORD})
    if status >= 300:
        raise SystemExit(f"login failed with {status}: {result}\nregistration said: {registration}")

    if must("GET", "/contacts?limit=1")["total"] == 0:
        soon = TODAY + datetime.timedelta(days=5)
        for contact in (
            {"firstname": "Mira", "lastname": "Meerkat", "email": "mira@example.com",
             "birthday": f"1990-{soon:%m-%d}", "circles": ["Friends"]},
            {"firstname": "Milo", "lastname": "Meerkat", "phone": "+49 30 1234567", "circles": ["Work"]},
        ):
            must("POST", "/contacts", contact)

    if api("GET", "/carddav/connection")[0] == 404:
        # First run only: writing these again would undo later edits and deletions.
        seed_baikal()
        must("PUT", "/carddav/connection", {
            "base_url": f"{BAIKAL}/",
            "address_book_path": f"/dav.php/addressbooks/{USER}/default/",
            "address_book_name": "Stage contacts",
            "username": USER,
            "password": PASSWORD,
            "direction": "two_way",
        })

    calendars = must("GET", "/calendars")
    if isinstance(calendars, dict):
        calendars = next((v for v in calendars.values() if isinstance(v, list)), [])
    if not calendars:
        calendars = [must("POST", "/calendars", {
            "name": "Stage calendar",
            "url": f"{BAIKAL}/calendars/{USER}/default/",
            "username": USER,
            "password": PASSWORD,
        })]


    if not must("GET", "/immich/connection")["connected"]:
        must("PUT", "/immich/connection", {"base_url": IMMICH, "api_key": new_immich_key(), "push_birthdays": True})


def sync_immich():
    status, result = api("POST", "/immich/sync")
    if status not in (202, 409):
        raise SystemExit(f"Immich sync did not start: {status} {result}")
    for _ in range(60):
        time.sleep(1)
        connection = must("GET", "/immich/connection")
        if not connection["sync_running"]:
            break
    else:
        raise SystemExit("Immich sync is still running after 60 seconds")
    if connection["last_sync_error"]:
        raise SystemExit(f"Immich sync failed: {connection}")
    print("Immich sync:", json.dumps(connection["last_sync_stats"]))


def sync_contacts():
    status, result = api("POST", "/carddav/connection/sync")
    if status not in (202, 409):
        raise SystemExit(f"contact sync did not start: {status} {result}")
    for _ in range(60):
        time.sleep(1)
        connection = must("GET", "/carddav/connection")
        if not connection["sync_running"]:
            break
    else:
        raise SystemExit("contact sync is still running after 60 seconds")
    if connection["last_sync_status"] != "success":
        raise SystemExit(f"contact sync failed: {connection}")
    print("contact sync:", json.dumps(connection.get("last_sync_stats")))


if __name__ == "__main__":
    seed_meerkat(seed_immich())
    sync_contacts()
    # After the contact sync, so the contacts pulled from Baikal can match Immich people.
    sync_immich()
    print("seeded")
