#!/usr/bin/env python3
"""Fetch a URL and extract fields by CSS selector into a JSON object.

Stdlib-only on purpose: no third-party install so the example stays portable.
Handles a few common selector shapes (tag, tag.class, #id) via html.parser.
This is a demo helper, not a framework.
"""
from __future__ import annotations

import argparse
import json
import sys
import urllib.request
from html.parser import HTMLParser


class _Collector(HTMLParser):
    def __init__(self, tag: str, attr: str | None, value: str | None) -> None:
        super().__init__()
        self._tag = tag
        self._attr = attr
        self._value = value
        self._depth = 0
        self._capturing = False
        self.text: list[str] = []

    def handle_starttag(self, tag: str, attrs: list[tuple[str, str | None]]) -> None:
        if tag != self._tag:
            if self._capturing:
                self._depth += 1
            return
        if self._attr is None:
            self._capturing = True
            self._depth = 1
            return
        for name, val in attrs:
            if name == self._attr and val is not None and self._value in val.split():
                self._capturing = True
                self._depth = 1
                return

    def handle_endtag(self, tag: str) -> None:
        if self._capturing and tag == self._tag:
            self._depth -= 1
            if self._depth <= 0:
                self._capturing = False

    def handle_data(self, data: str) -> None:
        if self._capturing:
            self.text.append(data.strip())


def _parse_selector(sel: str) -> tuple[str, str | None, str | None]:
    if "." in sel:
        tag, cls = sel.split(".", 1)
        return (tag or "div", "class", cls)
    if sel.startswith("#"):
        return ("*", "id", sel[1:])
    return (sel, None, None)


def _extract(html: str, selector: str) -> str:
    tag, attr, value = _parse_selector(selector)
    parser = _Collector(tag, attr, value)
    parser.feed(html)
    return " ".join(t for t in parser.text if t).strip()


def main(argv: list[str]) -> int:
    ap = argparse.ArgumentParser(description="Scrape fields from a URL by CSS selector.")
    ap.add_argument("url")
    ap.add_argument(
        "--field",
        action="append",
        default=[],
        metavar="NAME=SELECTOR",
        help="field name and CSS selector, e.g. title=h1.product-title",
    )
    args = ap.parse_args(argv)

    with urllib.request.urlopen(args.url, timeout=30) as resp:  # noqa: S310 (demo)
        html = resp.read().decode("utf-8", errors="replace")

    record: dict[str, str] = {}
    for spec in args.field:
        if "=" not in spec:
            print(f"bad --field {spec!r}, want NAME=SELECTOR", file=sys.stderr)
            return 2
        name, selector = spec.split("=", 1)
        record[name] = _extract(html, selector)

    json.dump(record, sys.stdout, indent=2, ensure_ascii=False)
    sys.stdout.write("\n")
    return 0


if __name__ == "__main__":
    raise SystemExit(main(sys.argv[1:]))
