"""Discovery implementation for the apps Bash# skill."""

import argparse
from concurrent.futures import ThreadPoolExecutor
from datetime import date, datetime, timedelta, timezone
import hashlib
import http.client
import ipaddress
import json
import os
from pathlib import Path
import re
import socket
import ssl
import subprocess
import sys
import tempfile
import threading
from time import monotonic
from urllib.parse import parse_qs, urlencode, urljoin, urlsplit, urlunsplit


HERE = Path(__file__).resolve().parent
SCHEMA = "bashy-app-records-v1"
MAX_CACHE_RECORDS = 250
FIELDS = {"topics", "reach", "publisher", "terms", "route", "last_release",
          "observation", "site_description", "licence", "archived"}
PROVIDER_HELP = ("Run bashy providers search and use --provider NAME or set "
                 "BASHY_APPS_SEARCH_PROVIDER to choose a web search provider.")


def quote(value):
    return json.dumps(value, ensure_ascii=True, allow_nan=False)


def read_bounded(stream, cap):
    data = bytearray()
    while len(data) <= cap:
        chunk = stream.read(min(65536, cap + 1 - len(data)))
        if not chunk:
            return bytes(data)
        data.extend(chunk)
    raise ValueError("response exceeds the size limit")


def deadline(action, seconds):
    """Bound DNS, TLS, redirects and trickling responses together."""
    outcome = []
    done = threading.Event()

    def run():
        try:
            outcome.append((action(), None))
        except Exception as exc:
            outcome.append((None, exc))
        finally:
            done.set()

    threading.Thread(target=run, daemon=True).start()
    if not done.wait(seconds):
        raise TimeoutError("source timed out")
    value, exc = outcome[0]
    if exc:
        raise exc
    return value


def call(argv, limits, payload=None, expect_json=True):
    """Read a door's stdout under a byte cap and kill it at the deadline."""
    with tempfile.TemporaryFile() as stdin:
        if payload is not None:
            stdin.write(payload)
            stdin.seek(0)
        child_env = dict(os.environ)
        if argv[1] == "--bashsharp":
            # The example toolbox Go fence owns its module, even in an umbrella checkout.
            child_env["GOWORK"] = "off"
        with subprocess.Popen(argv, stdin=stdin, stdout=subprocess.PIPE, env=child_env,
                              stderr=subprocess.DEVNULL, bufsize=0) as process:
            def collect():
                output = read_bounded(process.stdout, limits["bytes"])
                if process.wait():
                    raise ValueError(f"door exited with status {process.returncode}")
                return json.loads(output) if expect_json else None

            try:
                return deadline(collect, limits["seconds"])
            finally:
                if process.poll() is None:
                    process.kill()


def object_rows(payload, key):
    rows = payload.get(key) if isinstance(payload, dict) else None
    if rows is None and isinstance(payload, dict) and key in payload:
        return []
    if not isinstance(rows, list) or not all(isinstance(row, dict) for row in rows):
        raise ValueError(f"expected a {key} list")
    return rows


def load_yaml(bashy, path, cap):
    with path.open("rb") as stream:
        payload = read_bounded(stream, cap)
    data = call([bashy, "lens", "-f", "yaml", "-t", "json"],
                {"bytes": 2 * 1024 * 1024, "seconds": 10}, payload)
    if not isinstance(data, dict):
        raise ValueError("expected a YAML mapping")
    return data


def public_ip(value):
    ip = ipaddress.ip_address(value)
    if isinstance(ip, ipaddress.IPv6Address) and ip.ipv4_mapped:
        ip = ip.ipv4_mapped
    return ip.is_global and not (ip.is_multicast or ip.is_reserved or ip.is_loopback
                                or ip.is_link_local or ip.is_private)


def url_parts(raw):
    if (not isinstance(raw, str) or len(raw) > 768 or
            any(ord(char) < 33 or ord(char) > 126 or char == "\\" for char in raw)):
        raise ValueError("invalid public HTTPS address")
    parts = urlsplit(raw)
    if (parts.scheme != "https" or not parts.hostname or parts.username is not None
            or parts.port not in (None, 443)):
        raise ValueError("expected public HTTPS on its standard port")
    host = parts.hostname.rstrip(".")
    try:
        ipaddress.ip_address(host)
    except ValueError:
        if ("." not in host or not re.fullmatch(r"[a-z0-9.-]+", host)
                or host.endswith((".local", ".localhost", ".internal", ".home.arpa"))):
            raise ValueError("expected a public DNS name")
    else:
        if not public_ip(host):
            raise ValueError("non-public address refused")
    return parts


def public_url(raw, listing_keys=None):
    try:
        parts = url_parts(raw)
    except ValueError:
        return ""
    # Search links can carry tracking and account identifiers.
    query = ""
    if listing_keys and parts.hostname in listing_keys:
        name = listing_keys[parts.hostname]
        value = parse_qs(parts.query).get(name, [""])[0]
        if re.fullmatch(r"[a-zA-Z0-9_.-]{1,128}", value):
            query = urlencode({name: value})
    return urlunsplit(("https", parts.netloc.lower(), parts.path or "/", query, ""))


def host_of(url):
    return (urlsplit(url).hostname or "").rstrip(".").removeprefix("www.")


def resolved_addresses(host, resolve=socket.getaddrinfo):
    addresses = resolve(host, 443, type=socket.SOCK_STREAM)
    if not addresses or any(not public_ip(item[4][0]) for item in addresses):
        raise ValueError("DNS resolved to a non-public address")
    return addresses


def https_request(url, seconds):
    expires = monotonic() + seconds
    parts = url_parts(url)
    host = parts.hostname
    # Connect to the checked sockaddr directly. Preserve the original hostname
    # for both SNI and certificate verification. Do not use a proxy or cookies.
    addresses = resolved_addresses(host)
    connection = http.client.HTTPSConnection(host, timeout=seconds)

    def connect(_address, timeout, *_args, **_kwargs):
        for family, kind, protocol, _canon, sockaddr in addresses:
            remaining = expires - monotonic()
            if remaining <= 0:
                raise TimeoutError("source timed out")
            sock = socket.socket(family, kind, protocol)
            sock.settimeout(min(timeout, remaining))
            try:
                sock.connect(sockaddr)
                return sock
            except OSError:
                sock.close()
        raise OSError("public HTTPS connection failed")

    connection._create_connection = connect
    target = urlunsplit(("", "", parts.path or "/", parts.query, ""))
    try:
        connection.request("GET", target, headers={
            "Accept": "application/json, text/plain", "Accept-Encoding": "identity",
            "User-Agent": "bashy-apps-discovery/1",
        })
        return connection, connection.getresponse()
    except BaseException:
        connection.close()
        raise


def fetch(url, limits, request=https_request, same_origin=False):
    expires = monotonic() + limits["seconds"]

    def read():
        current = url
        origin = url_parts(url).netloc
        for redirects in range(limits["redirects"] + 1):
            url_parts(current)
            remaining = expires - monotonic()
            if remaining <= 0:
                raise TimeoutError("source timed out")
            connection, response = request(current, remaining)
            try:
                if response.status in (301, 302, 303, 307, 308):
                    location = response.getheader("Location")
                    if not location or redirects == limits["redirects"]:
                        raise ValueError("redirect limit reached or location missing")
                    current = urljoin(current, location)
                    if same_origin and url_parts(current).netloc != origin:
                        raise ValueError("cross-origin site redirect refused")
                    continue
                if response.status != 200:
                    raise ValueError(f"HTTP {response.status}")
                if response.getheader("Content-Encoding") not in (None, "", "identity"):
                    raise ValueError("unsupported response encoding")
                length = response.getheader("Content-Length")
                if length is not None and int(length) > limits["bytes"]:
                    raise ValueError("response exceeds the size limit")
                return current, read_bounded(response, limits["bytes"])
            finally:
                connection.close()

    return deadline(read, limits["seconds"])


def text(value, limit=512):
    return value[:limit].strip() if isinstance(value, str) else ""


def words(value):
    return " ".join(re.findall(r"[a-z0-9]+", value.casefold()))


def string_list(value):
    return [text(item) for item in value[:48] if isinstance(item, str)] if isinstance(value, list) else []


def matching_topics(values, vocabulary):
    combined = " " + " ".join(words(value) for value in values) + " "
    return [topic for topic, aliases in vocabulary.items()
            if any(f" {words(label)} " in combined for label in [topic, *aliases])]


def valid_date(raw):
    try:
        value = date.fromisoformat(raw)
        return value if value.isoformat() == raw else None
    except (ValueError, TypeError):
        return None


def observed_date(raw, today):
    value = valid_date(text(raw, 10))
    return value.isoformat() if value and value <= today else today.isoformat()


def evidence(field, value, source, when):
    return {"field": field, "value": value, "source": source, "date": when}


def record(name, url, publisher, when, days, facts):
    return {"name": name, "url": url, "publisher": publisher,
            "verified": when.isoformat(), "expires": (when + timedelta(days=days)).isoformat(),
            "evidence": facts}


def records(payload):
    if not isinstance(payload, dict) or payload.get("schema") != SCHEMA:
        raise ValueError("invalid record schema")
    for row in object_rows(payload, "records"):
        verified, expires = valid_date(row.get("verified")), valid_date(row.get("expires"))
        if (not text(row.get("name")) or not public_url(row.get("url"))
                or "publisher" not in row
                or (row["publisher"] is not None and not text(row["publisher"]))
                or not verified or not expires or verified >= expires):
            raise ValueError("invalid app record")
        for fact in object_rows(row, "evidence"):
            if (fact.get("field") not in FIELDS or "value" not in fact or
                    not public_url(fact.get("source")) or not valid_date(fact.get("date"))):
                raise ValueError("invalid app evidence")
        yield row


def normalize(payload, source, cfg, today):
    """Interpret only the door's documented fields. Snippets confer no authority."""
    door = source["door"]
    key = {"search": "results", "registry": "servers", "toolbox": "candidates"}[door]
    for hit in object_rows(payload, key)[:cfg["results_per_source"]]:
        if door == "registry":
            server = hit.get("server")
            if not isinstance(server, dict):
                continue
            metadata = hit.get("_meta")
            official = metadata.get("io.modelcontextprotocol.registry/official") if isinstance(metadata, dict) else None
            if not isinstance(official, dict):
                official = {}
            if official.get("status") not in (None, "active"):
                continue
            name = text(server.get("title") or server.get("name"), 150)
            description = text(server.get("description"), 2000)
            address = public_url(server.get("websiteUrl"))
            repo = server.get("repository")
            if not address and isinstance(repo, dict):
                address = public_url(repo.get("url"))
            origin = public_url(source["url"])
            when = today.isoformat()
        elif door == "toolbox":
            address = public_url(hit.get("address"))
            name = urlsplit(address).path.rsplit("/", 1)[-1]
            description = ""
            origin = address
            when = today.isoformat()
        else:
            address = public_url(hit.get("url"), cfg["listing_keys"])
            name = text(hit.get("title"), 150)
            description = text(hit.get("snippet"), 2000)
            origin = address
            when = observed_date(hit.get("retrieved_at"), today)

        if not (address and name):
            continue
        facts = [evidence("observation", {"title": name, "excerpt": description,
                                         "door": source["id"]}, origin, when)]
        topics = matching_topics([name, description], cfg["topics"])
        if topics:
            facts.append(evidence("topics", topics, origin, when))
        if door == "registry":
            release = valid_date(text(official.get("publishedAt"), 10))
            if release and release <= today:
                facts.append(evidence("last_release", release.isoformat(), origin, when))
            for remote in object_rows({"remotes": server.get("remotes")}, "remotes"):
                endpoint = public_url(remote.get("url"))
                if endpoint and remote.get("type") in ("sse", "streamable-http"):
                    facts.append(evidence("route", {"kind": "mcp", "address": endpoint},
                                          origin, when))
        if door == "toolbox":
            if isinstance(hit.get("archived"), bool):
                facts.append(evidence("archived", hit["archived"], origin, when))
            licence = text(hit.get("licence"), 90)
            if licence:
                facts.append(evidence("licence", licence, origin, when))
        yield record(name, address, None, today, cfg["record_days"], facts)


def within_domain(host, domain):
    return host == domain or host.endswith("." + domain)


def candidate_key(row, cfg, starters):
    host = host_of(row["url"])
    for seed in starters:
        if seed["publisher"] and within_domain(host, seed["publisher"]):
            return seed["publisher"]
    if any(within_domain(host, domain) for domain in cfg["listing_domains"]):
        return row["url"]
    return host


def combine(rows, cfg, starters):
    groups = {}
    for row in rows:
        key = candidate_key(row, cfg, starters)
        groups.setdefault(key, []).append(row)
    for key, group in sorted(groups.items()):
        # Prefer a sourced identity over a page title. Select facts by identity,
        # never by the file from which the record was loaded.
        group.sort(key=lambda row: (
            not any(fact["field"] == "publisher" for fact in row["evidence"]),
            urlsplit(row["url"]).path != "/",
            len(row["name"]), row["name"], row["url"]))
        representative = dict(group[0])
        latest = {}
        for row in group:
            for fact in row["evidence"]:
                key = (fact["field"], fact["source"],
                       "" if fact["field"] in ("observation", "site_description") else quote(fact["value"]))
                if key not in latest or (fact["date"], quote(fact)) > (latest[key]["date"], quote(latest[key])):
                    latest[key] = fact
        representative["evidence"] = [latest[key] for key in sorted(latest)]
        representative["verified"] = max(row["verified"] for row in group)
        representative["expires"] = max(row["expires"] for row in group)
        yield representative


def site_probe(row, cfg, today, fetcher):
    # The current site explore door follows URLs announced in fetched text.
    # Read its root discovery surface with the public-only transport instead.
    target = urljoin(row["url"], cfg["site_path"])
    final, blob = fetcher(target, cfg["limits"], same_origin=True)
    head, _, block = blob.decode("utf-8", errors="replace").replace("\r\n", "\n").partition("\n\n")
    fields = {}
    for line in head.splitlines():
        key, _, value = line.partition(":")
        fields[key.strip()] = value.strip()
    # This is an announcement only. Do not follow URLs, execute or interpret
    # the agent block, or grant permissions on the strength of the response.
    if (not block.startswith("## For agents {#agents}") or not fields.get("shape")
            or not (fields.get("mcp") or fields.get("skill"))
            or host_of(public_url(fields.get("site"))) != host_of(final)):
        return None
    return evidence("site_description", text(block, 2000), final, today.isoformat())


def reach_input(facts, profile, cfg):
    groups = {}
    for fact in facts:
        value = fact["value"]
        if not isinstance(value, dict):
            continue
        host = host_of(fact["source"])
        owner = next((owner for domain, owner in cfg["survey_sources"].items()
                      if within_domain(host, domain)), None)
        region = value.get("region", "world")
        if not owner or not isinstance(region, str):
            continue
        if region not in ("world", profile.get("region")):
            continue
        bands = value.get("age_bands")
        age = profile.get("age_band", "")
        percent = bands.get(age) if isinstance(bands, dict) and age else value.get("percent")
        if type(percent) not in (int, float) or not 0 <= percent <= 100:
            continue
        scope = (region, age if isinstance(bands, dict) else "")
        groups.setdefault(scope, {})[owner] = (percent, fact)
    for scope in sorted(groups, key=lambda key: (key[0] == "world", not key[1], key)):
        independent = groups[scope]
        if len(independent) >= 2:
            return min(percent for percent, _ in independent.values()), [
                fact for _, fact in independent.values()]
    return None, []


def editable_distance(left, right):
    # Only distance 0 or 1 (including a transposition) is needed for the guard.
    if abs(len(left) - len(right)) > 1:
        return False
    if len(left) > len(right):
        left, right = right, left
    index = next((i for i, char in enumerate(left) if char != right[i]), len(left))
    if len(left) != len(right):
        return left[index:] == right[index + 1:]
    return (left[index:] == right[index:] or left[index + 1:] == right[index + 1:]
            or (left[index:index+2] == right[index:index+2][::-1]
                and left[index+2:] == right[index+2:]))


def similar_names(left, right):
    left, right = (words(name).replace(" ", "") for name in (left, right))
    return left == right or (min(len(left), len(right)) >= 4 and editable_distance(left, right))


def publisher_facts(row, address, facts, cfg):
    if not row["publisher"]:
        return []
    host = host_of(address)
    claims = [fact for fact in facts if fact["value"] == row["publisher"]]
    official = [fact for fact in claims if within_domain(host, row["publisher"])
                and row["publisher"]
                       and within_domain(host_of(fact["source"]), row["publisher"])]
    if official:
        return official
    independent = {owner: fact for fact in claims
                   for domain, owner in cfg["survey_sources"].items()
                   if within_domain(host_of(fact["source"]), domain)}
    return list(independent.values()) if len(independent) >= 2 else []


def evaluate(row, profile, needed, cfg, today):
    facts = row["evidence"]

    def by(field):
        return [fact for fact in facts if fact["field"] == field]

    # A stale seed is still a guide, with its evidence dates visible.
    cutoff = today - timedelta(days=cfg["record_days"])
    current = [fact for fact in facts if cutoff <= valid_date(fact["date"]) <= today]
    terms = [fact for fact in current if fact["field"] == "terms"]
    publications = [fact for fact in current if fact["field"] == "publisher"]
    route_facts = [fact for fact in current if fact["field"] == "route"
                   and isinstance(fact["value"], dict)]
    topics = by("topics")
    matched = {topic for item in topics for topic in string_list(item["value"])
               if topic in needed}
    fit = 100 * len(matched) / len(needed) if needed and topics else None
    reach, reach_facts = reach_input(by("reach"), profile, cfg)
    inputs = {
        "fit": (fit, topics + [evidence("profile_match", len(matched), "local profile", today.isoformat())]
                if fit is not None else []),
        "reach": (reach, reach_facts),
        "openness": (None, []),
        "terms": (None, []),
        "effort": (None, []),
        "freshness": (None, []),
    }
    publication = by("last_release") or by("observation") or topics
    dated = [(valid_date(fact["value"]) if fact["field"] == "last_release"
              else valid_date(fact["date"]), fact) for fact in publication]
    dated = [(when, fact) for when, fact in dated if when and when <= today]
    if dated:
        when, fact = max(dated, key=lambda entry: entry[0])
        inputs["freshness"] = (max(0, 100 * (1 - (today - when).days / cfg["freshness_days"])), [fact])

    route, next_action, reason = "guide", "guide", "Terms are unknown."
    route_options = {"site": [fact for fact in current if fact["field"] == "site_description"]}
    for kind in cfg["route_order"]:
        options = route_options.get(kind, []) + [fact for fact in route_facts
                                                if fact["value"].get("kind") == kind]
        for option in options:
            site = option["field"] == "site_description"
            details = {"address": row["url"]} if site else option["value"]
            address = public_url(details.get("address"), cfg["listing_keys"])
            if not address:
                continue
            systems = string_list(details.get("systems"))
            if systems and profile.get("system") not in systems:
                continue
            assistants = string_list(details.get("assistants"))
            if assistants and profile.get("assistant") not in assistants:
                continue
            prerequisite = words(text(details.get("requires")))
            installed = profile["installed"]
            has = prerequisite and prerequisite in installed
            effort = 100 if has else cfg["effort"][kind]
            if inputs["openness"][0] is None:
                inputs["openness"] = (cfg["openness"][kind], [option])
                effort_facts = [option]
                if has:
                    source = installed[prerequisite]
                    effort_facts.append(evidence("availability", True, source, today.isoformat()))
                inputs["effort"] = (effort, effort_facts)
            publisher = publisher_facts(row, address, publications, cfg)
            allowed = [fact for fact in terms if isinstance(fact["value"], dict)
                       and fact["value"].get("route") == kind
                       and row["publisher"]
                       and within_domain(host_of(fact["source"]), row["publisher"])]
            decisions = {fact["value"].get("allows") is True for fact in allowed}
            if not publisher:
                reason = "Publisher could not be verified."
                continue
            if decisions != {True}:
                if allowed:
                    inputs["terms"] = (0, allowed)
                    reason = "Published terms do not permit this route."
                continue
            inputs["terms"] = (100, allowed)
            pinned = (re.fullmatch(r"[0-9a-f]{40}|[0-9a-f]{64}", text(details.get("commit")))
                      and re.fullmatch(r"[0-9a-f]{64}", text(details.get("sha256"))))
            if not any(fact["value"] is True for fact in by("archived")) and pinned:
                route, next_action, reason = kind, "add", "Verified publisher, terms and artifact pins."
            elif kind == "api":
                route, next_action, reason = kind, "build", "Published API terms permit building a connector."
            else:
                reason = "An active, pinned artifact is required."
            if route != "guide":
                return route_result(row, inputs, cfg, route, next_action, reason,
                                    {"address": address, "commit": details.get("commit"),
                                     "sha256": details.get("sha256"), "publisher_evidence": publisher})
    return route_result(row, inputs, cfg, route, next_action, reason, None)


def route_result(row, inputs, cfg, route, action, reason, artifact):
    score = sum(cfg["weights"][key] * value / 100
                for key, (value, _facts) in inputs.items() if value is not None)
    return {**row, "score": round(score, 4), "route": route, "next_action": action,
            "reason": reason, "artifact": artifact,
            "inputs": {key: {"value": None if value is None else round(value, 4),
                             "evidence": facts} for key, (value, facts) in inputs.items()}}


def rank(rows, profile, needed, cfg, today):
    candidates = [evaluate(row, profile, needed, cfg, today) for row in rows]
    def identity(row):
        return row["publisher"] or candidate_key(row, cfg, [])

    for row in candidates:
        reach = row["inputs"]["reach"]["value"]
        for other in candidates:
            other_reach = other["inputs"]["reach"]["value"]
            if (other_reach is not None and (reach is None or reach < other_reach)
                    and identity(row) != identity(other)
                    and similar_names(row["name"], other["name"])):
                row.update(route="guide", next_action="guide", artifact=None,
                           reason="Lookalike name under a different publisher.",
                           lookalike={"name": other["name"], "url": other["url"]})
                break
    return sorted(candidates, key=lambda row: (-row["score"], row["name"].casefold(), row["url"]))


def load_cache(directory, today, failures):
    try:
        paths = sorted(directory.glob("*.json"), key=lambda path: path.stat().st_mtime_ns,
                       reverse=True)[:MAX_CACHE_RECORDS]
    except OSError:
        failures.append({"source": "catalog", "reason": "could not list records"})
        return
    for path in paths:
        try:
            with path.open("rb") as stream:
                payload = json.loads(read_bounded(stream, 524288))
            for row in records(payload):
                if valid_date(row["verified"]) <= today < valid_date(row["expires"]):
                    yield row
        except (OSError, ValueError, UnicodeError):
            failures.append({"source": "catalog", "reason": "skipped an unreadable record"})


def save_cache(directory, rows):
    directory.mkdir(mode=0o700, parents=True, exist_ok=True)
    for row in rows:
        key = hashlib.sha256(row["url"].encode("utf-8")).hexdigest()
        stream = tempfile.NamedTemporaryFile(mode="w", encoding="utf-8", dir=directory,
                                             suffix=".tmp", delete=False)
        path = Path(stream.name)
        try:
            with stream:
                stream.write(quote({"schema": SCHEMA, "records": [row]}))
            os.replace(path, directory / (key + ".json"))
        finally:
            path.unlink(missing_ok=True)


def document_query(source, topics):
    query = source["query"].format(topic=topics[0], topics=" ".join(topics))
    entry = {"source": source["id"], "door": source["door"], "query": query}
    if source["door"] == "registry":
        entry["url"] = registry_query(source, query)
    return entry


def registry_query(source, query):
    return source["url"] + "?" + urlencode({"search": query, "version": "latest", "limit": 8})


def report(result, as_json):
    if as_json:
        print(quote(result))
        return
    for query in result.get("queries", []):
        print(f'{query["source"]}: {quote(query.get("url", query["query"]))}')
    for i, row in enumerate(result.get("candidates", []), 1):
        print(f'{i}. {quote(row["name"])} ({row["score"]:g}) {row["route"]} / {row["next_action"]}')
        print(f'   {quote(row["url"])}  {quote(row["reason"])}')
        for fact in row["evidence"]:
            print(f'   {fact["field"]} {quote(fact["value"])} '
                  f'({quote(fact["source"])}, {fact["date"]})')
    for fact in result.get("survey_leads", []):
        print(f'Survey lead: {quote(fact["value"])} ({quote(fact["source"])}, {fact["date"]})')
    for error in result.get("failures", []):
        print(f'Skipped {quote(error["source"])}: {quote(error["reason"])}')
    if result.get("provider_help"):
        print(result["provider_help"])
    if "charges" in result:
        print(f'Search requests: {result["charges"]["search-requests"]}')


def error_reason(exc):
    if isinstance(exc, TimeoutError):
        return "source timed out"
    if isinstance(exc, (json.JSONDecodeError, UnicodeError, TypeError, AttributeError)):
        return "invalid source data"
    if isinstance(exc, ValueError):
        return text(str(exc), 150)
    return "source unavailable"


def discover(args, bashy, cfg, starters, profile, directory, today, door=call, fetcher=fetch):
    requested = matching_topics([text(args.need)], cfg["topics"])
    preferences = matching_topics(string_list(profile.get("roles")) +
                                  string_list(profile.get("interests")), cfg["topics"])
    needed = list(dict.fromkeys(requested + preferences))
    queries = [document_query(source, needed[:4] or ["personal productivity"])
               for source in cfg["sources"]]
    result = {"schema": "bashy-app-discovery-v1"}
    if args.dry_run:
        return {**result, "queries": queries}

    failures = []
    limits = cfg["limits"]
    installed = {words(item): "local profile" for item in string_list(profile.get("has"))}

    def local_example(argv, path):
        try:
            return door([bashy, *argv], limits)
        except ValueError as exc:
            if str(exc) != "door exited with status 127":
                raise
            return door([bashy, "--bashsharp", str(HERE.parent / path), *argv[1:]], limits)

    try:
        inventory = local_example(["inventory", "--json"], "inventory/inventory.bsh")
        if not profile.get("system") and isinstance(inventory, dict):
            profile["system"] = text(inventory.get("os"))
        installed.update({words(text(row.get("item"))): "bashy inventory"
                          for row in object_rows(inventory, "rows")
                          if row.get("status") in ("ok", "ready")})
    except (OSError, ValueError, TypeError, AttributeError) as exc:
        failures.append({"source": "inventory", "reason": error_reason(exc)})
    profile["system"] = profile.get("system") or {"win32": "windows", "darwin": "macos"}.get(sys.platform, sys.platform)
    profile["installed"] = installed

    found, survey_links = [], []
    online, charged = False, 0
    for source, query in zip(cfg["sources"], queries):
        label, kind = source["id"], source["door"]
        if kind != "search" and not online:
            continue
        if args.run:
            try:
                door([bashy, "workflow", "charge", args.run, "search-requests=1"], limits, expect_json=False)
            except (OSError, ValueError, TypeError, AttributeError):
                failures.append({"source": label, "reason": "workflow search charge failed"})
                break
        charged += 1
        try:
            if kind == "search":
                argv = [bashy, "search", "--json", "--max", str(cfg["results_per_source"])]
                if args.provider:
                    argv.extend(["--provider", args.provider])
                response = door([*argv, "--", query["query"]], limits)
            elif kind == "toolbox":
                response = local_example(["toolbox", "find", "--json", "--", query["query"]],
                                         "toolbox/toolbox.bsh")
            else:
                _final, blob = fetcher(query["url"], limits, same_origin=True)
                response = json.loads(blob)
            rows = list(normalize(response, source, cfg, today))
            if kind == "search":
                online = True
            if source.get("kind") == "survey":
                survey_links.extend(row["evidence"][0] for row in rows)
            else:
                found.extend(rows)
        except (OSError, ValueError, TypeError, AttributeError, http.client.HTTPException) as exc:
            failures.append({"source": label, "reason": error_reason(exc)})

    if online:
        discovered = list(combine([*load_cache(directory, today, failures), *found], cfg, starters))
        rows = list(combine([*starters, *discovered], cfg, starters))
        # Probe one root per host. Choose the most relevant leads before
        # truncating the probe set, independently of any starter designation.
        prioritized = rank(rows, profile, needed, cfg, today)
        hosts = {}
        for row in prioritized:
            host = host_of(row["url"])
            if any(within_domain(host, domain) for domain in cfg["listing_domains"]):
                continue
            hosts.setdefault(host, row)
        pending = list(hosts.items())[:cfg["site_probes"]]
        descriptions = {}

        def probe(item):
            host, row = item
            try:
                return host, site_probe(row, cfg, today, fetcher), None
            except (OSError, ValueError, http.client.HTTPException) as exc:
                return host, None, error_reason(exc)

        with ThreadPoolExecutor(max_workers=4) as pool:
            for host, fact, error in pool.map(probe, pending):
                if fact:
                    descriptions[host] = fact
                elif error and error != "HTTP 404":
                    failures.append({"source": host, "reason": error})
        for row in rows:
            host = host_of(row["url"])
            if host in descriptions:
                row["evidence"].append(descriptions[host])
        # Persist new leads only. A cache hit alone does not extend a record.
        fresh = {candidate_key(row, cfg, starters) for row in found}
        to_save = []
        for row in discovered:
            if candidate_key(row, cfg, starters) in fresh:
                if host_of(row["url"]) in descriptions:
                    row["evidence"].append(descriptions[host_of(row["url"])])
                to_save.append(row)
        if to_save:
            try:
                save_cache(directory, to_save)
            except OSError:
                failures.append({"source": "catalog", "reason": "could not save discovered records"})
    else:
        rows = starters

    return {**result, "candidates": rank(rows, profile, needed, cfg, today)[:args.max],
            "failures": failures, "charges": {"search-requests": charged},
            "survey_leads": survey_links, "evidence_trust": "untrusted data",
            "provider_help": None if online else PROVIDER_HELP}


def main(argv):
    bashy, *argv = argv
    parser = argparse.ArgumentParser(prog="bashy apps")
    verbs = parser.add_subparsers(dest="verb", required=True)
    command = verbs.add_parser("discover")
    command.add_argument("need", metavar="NEED", nargs="?", default="")
    command.add_argument("--profile", type=Path)
    command.add_argument("--provider", default=os.getenv("BASHY_APPS_SEARCH_PROVIDER"))
    command.add_argument("--run")
    command.add_argument("--max", type=int, default=10)
    command.add_argument("--dry-run", action="store_true")
    command.add_argument("--json", action="store_true")
    args = parser.parse_args(argv)
    if not 1 <= args.max <= 100:
        command.error("--max must be between 1 and 100")
    if args.run and not re.fullmatch(r"[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}", args.run):
        command.error("--run must be a workflow run ID")

    home = Path(os.getenv("BASHY_HOME") or Path.home() / ".bashy") / "apps"
    try:
        cfg = load_yaml(bashy, HERE / "sources.yaml", 32768)
        starters = list(records(load_yaml(bashy, HERE / "starters.yaml", 65536)))
        profile_path = args.profile or home / "profile.yaml"
        profile = load_yaml(bashy, profile_path, 16384) if args.profile or profile_path.is_file() else {}
        for key in ("region", "age_band", "system", "assistant"):
            profile[key] = text(profile.get(key), 80)
        today = datetime.now(timezone.utc).date()
        report(discover(args, bashy, cfg, starters, profile, home / "catalog", today), args.json)
    except (OSError, ValueError, TypeError, AttributeError) as exc:
        print("apps: " + quote(error_reason(exc)), file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
