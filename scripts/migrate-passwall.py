#!/usr/bin/env python3
"""Convert `uci show passwall` output into Causeway node JSON.

Usage:
  ssh root@192.168.20.1 'uci -q show passwall' | \
    python3 scripts/migrate-passwall.py > /root/passwall-nodes.json

Output is a JSON object with `nodes`, `active` and `skipped`. The output
contains node credentials; write it to a root-only file and delete it after
importing with `causeway nodes import <file>`.
"""

import json
import re
import shlex
import sys

LINE_RE = re.compile(r"^passwall\.([^.=]+)\.([^=]+)=(.*)$")


def uci_value(raw):
    raw = raw.strip()
    try:
        parts = shlex.split(raw)
    except ValueError:
        parts = [raw]
    return parts[0] if parts else ""


def parse_uci(text):
    sections = {}
    for line in text.splitlines():
        match = LINE_RE.match(line.strip())
        if not match:
            continue
        section, key, raw = match.groups()
        sections.setdefault(section, {})[key] = uci_value(raw)
    return sections


def truthy(value):
    return str(value).strip().lower() in ("1", "true", "yes", "on")


def alpn(value):
    if not value or value.strip().lower() == "default":
        return []
    return [item.strip() for item in value.split(",") if item.strip()]


def transport(fields):
    kind = (fields.get("transport") or "raw").strip().lower()
    if kind in ("raw", "tcp", ""):
        return {"type": "tcp"}
    if kind == "ws":
        return {"type": "ws", "path": fields.get("ws_path") or "/", "host": fields.get("ws_host") or ""}
    if kind == "grpc":
        return {"type": "grpc", "service_name": fields.get("grpc_serviceName") or ""}
    if kind in ("http", "h2"):
        return {"type": "http", "host": fields.get("http_host") or "", "path": fields.get("http_path") or "/"}
    return {"type": kind}


def tls_block(fields):
    server_name = fields.get("tls_serverName") or fields.get("sni") or fields.get("address") or ""
    block = {
        "server_name": server_name,
        "insecure": truthy(fields.get("tls_allowInsecure")),
        "fingerprint": fields.get("fingerprint") or "",
        "reality": truthy(fields.get("reality")),
        "public_key": fields.get("reality_publicKey") or "",
        "short_id": fields.get("reality_shortId") or "",
    }
    values = alpn(fields.get("alpn") or fields.get("tuic_alpn") or "")
    if values:
        block["alpn"] = values
    if not block["insecure"]:
        block.pop("insecure")
    if not block["reality"]:
        block.pop("reality")
        block.pop("public_key")
        block.pop("short_id")
    if not block["fingerprint"]:
        block.pop("fingerprint")
    return block


def common(fields):
    return {
        "name": fields.get("remarks") or fields.get("address") or "",
        "server": fields.get("address") or "",
        "port": int(fields.get("port") or 0),
    }


def convert(section, fields):
    node_type = fields.get("type", "")
    protocol = (fields.get("protocol") or "").lower()
    if protocol.startswith("_") or not fields.get("address"):
        return None, "shunt/placeholder node"
    if node_type == "SSR":
        return None, "sing-box 1.14 removed ShadowsocksR"
    if node_type == "Xray":
        node = common(fields)
        node["protocol"] = protocol
        node["password"] = fields.get("password") or ""
        node["uuid"] = fields.get("uuid") or ""
        node["flow"] = fields.get("flow") or ""
        node["transport"] = transport(fields)
        node["tls"] = tls_block(fields)
        if protocol not in ("trojan", "vless"):
            return None, "unsupported Xray protocol: " + protocol
    elif node_type == "Trojan-Plus":
        node = common(fields)
        node["protocol"] = "trojan"
        node["password"] = fields.get("password") or ""
        node["transport"] = transport(fields)
        node["tls"] = tls_block(fields)
        node["tls"]["insecure"] = True
    elif node_type == "sing-box":
        node = common(fields)
        if protocol == "tuic":
            node["protocol"] = "tuic"
            node["uuid"] = fields.get("uuid") or ""
            node["password"] = fields.get("password") or ""
            node["congestion"] = fields.get("tuic_congestion_control") or "bbr"
            node["transport"] = {"type": "tcp"}
            node["tls"] = tls_block(fields)
        elif protocol == "hysteria2":
            node["protocol"] = "hysteria2"
            node["password"] = fields.get("hysteria2_auth_password") or ""
            node["transport"] = {"type": "tcp"}
            node["tls"] = tls_block(fields)
        elif protocol == "trojan":
            node["protocol"] = "trojan"
            node["password"] = fields.get("password") or ""
            node["transport"] = transport(fields)
            node["tls"] = tls_block(fields)
        else:
            return None, "unsupported sing-box protocol: " + protocol
    else:
        return None, "unsupported node type: " + node_type

    if node["port"] < 1 or node["port"] > 65535:
        return None, "invalid port"
    if not node.get("password") and not node.get("uuid"):
        return None, "missing credentials"
    return node, None


def main():
    sections = parse_uci(sys.stdin.read())
    global_fields = sections.get("@global[0]", {})
    active_section = global_fields.get("node", "")
    nodes = []
    skipped = []
    active = ""
    for section, fields in sections.items():
        if section.startswith("@"):
            continue
        node, reason = convert(section, fields)
        if node is None:
            if reason and fields.get("type"):
                skipped.append({"name": fields.get("remarks") or section, "reason": reason})
            continue
        nodes.append(node)
        if section == active_section:
            active = node["name"]
    json.dump({"nodes": nodes, "active": active, "skipped": skipped}, sys.stdout, ensure_ascii=False, indent=2)
    sys.stdout.write("\n")
    if skipped:
        print("skipped %d node(s): %s" % (len(skipped), ", ".join(item["name"] for item in skipped)), file=sys.stderr)
    print("converted %d node(s); output contains credentials" % len(nodes), file=sys.stderr)


if __name__ == "__main__":
    main()
