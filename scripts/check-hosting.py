"""Audit the complete hosting contract, including glossary rows and literals."""
from pathlib import Path
import re
import runpy
import sys
import unicodedata

ROOT = Path(__file__).resolve().parents[1]
DOC = ROOT / "docs/hosting.md"
SDK = runpy.run_path(str(ROOT / "scripts/check-client-contract.py"))
GLOSSARY = {"G10", "G11", "G15", "G16", "G18", "G22", "G38", "G39", "G17", "G19", "G24", "G41", "G42"}
# Keep exact identifiers, protocol names and measured units distinct from prose.
LITERALS = {"29dc467", "RegisterWorkers", "RunWorkers", "Close", "e77bab7", "WatchChanges", "AckChanges", "Runtime.NewClient", "resource_exhausted", "unavailable",
            "LoadWorkers", "OpenWorkers", "WithWorkers", "LinkServingSamples", "Workers.Close", "WorkersConfig.Keyspaces",
            "FLASHLIGHT_WORKLOADS", "ttl", "projection", "ttl,projection", "all", "nil"}
FIXED = SDK["FIXED"] | set("Apply CA Carabiner Connect Document Group KiB MiB RPC RPCs SAN SANs TLS URI".split())
# Product vocabulary from the linked identity, Prometheus and Go contracts.
EXTERNAL = set("Keyspace Keyspaces assignment assignments asynchronous credentials deliveries delivery feed grants managed manifest partition principal progress retry static Direct Handler Hitch Runtime admission caller certificate chain client clients Namespace Namespaces Camp deadline deadlines identity listener measurements metric metrics projection route scrape storage stream unary watch watches worker workers Task Tasks Workloads publisher feedback governor buffer deployment file cost costs".split())
# Standard English, including verb inflections, headings and descriptions.
PROSE = SDK["PROSE"] | set("""
allow cancel choose during ids idle issue local measure permission requirements slots standalone startup
supplying whether accepting accepts accessing acknowledge acquired active actual address adds admitted
all apply assembles available begins below binding boundary but bypass cancellation capacity change
class collectors commands completion completions contribute controls cover decode decoding default
defaults delivered disclosing duplicate eight empty encoded enforced entire even exact external extra
fails failure families final finish flush forged framing header headers here idempotent immediately
including initialize injected interrupt invocation key known latency later leaf lookup management
manifests matching most named new occupancy occupied omits only opens optional other outlive owns
package parser per pool procedures protected recorded registered registers rejections release releases reservations
reopening requests requires reserved reserves samples second seconds serve serving setting settings
signed size slot specific stay still succeed these timeout timeouts trusted unacknowledged under value
verified while rebuild compare keep load repeated return run see temporary they timers validate
acknowledges acts against applications choices cleanup dedicated delay different distinct errors
extends handle importing inspect instances may module none now pending prevents processing returning
routes sample scans selects tagged terminal together trigger start explicitly defined bounded starting returns hold command completed
 enabled omitted require unknown selections selection nor receives opened role mode handler output register selected tasks join joining closing detached loop private binds split keeps registration declares cost ttl contracts
 belongs need repeat must match
""".split())


def audit(source, inventory=False):
    parts = re.split(r"^\*\*FL-((?:HOST|EVT)-\d+)\*\* ", source, flags=re.M)
    if parts[1::2] != [f"HOST-{i:02d}" for i in range(1, 7)] + ["EVT-01", "EVT-02", "EVT-03", "EVT-04"]:
        raise ValueError("Missing or duplicate requirement")
    sections = dict(zip(parts[1::2], parts[2::2]))
    terms = {}
    for ident, term, meaning, refs in re.findall(r"^\| (G\d+) \| (.+?) \| (.+?) \| (.+?) \|$", source, re.M):
        if ident in terms.values() or term.casefold() in {x.casefold() for x in terms} or not meaning.strip():
            raise ValueError(f"Duplicate or empty definition {ident}")
        terms[term] = ident
        group = "EVT" if ident in {"G17", "G19", "G24", "G41", "G42"} else "HOST"
        for ref in refs.split(", "):
            if not re.search(r"\b" + re.escape(term) + r"\b", sections.get(f"{group}-{ref}", "")):
                raise ValueError(f"{term} missing in FL-{group}-{ref}")
    if set(terms.values()) != GLOSSARY:
        raise ValueError("Missing hosting glossary entry")
    words = re.compile(r"\b(?:" + "|".join(map(re.escape, sorted(terms, key=len, reverse=True))) + r")\b")
    errors = []
    for number, line in enumerate(source.splitlines(), 1):
        def record(match, category):
            if inventory:
                print(f"{DOC}:{number}:{match.start()+1}\t{category}\t{match[0]}")
            return " " * len(match[0])
        if unicodedata.normalize("NFKC", line) != line:
            errors.append(f"{DOC}:{number} normalize spelling")
        line = re.sub(r"\]\([^)]+\)|\b(?:FL-(?:HOST|EVT)(?:-\d+)?|G\d+|MET-01|30-second|\d+)\b",
                      lambda m: record(m, "reference or quantity"), line)
        for token in re.findall(r"`([^`]+)`", line):
            if token not in LITERALS:
                errors.append(f"{DOC}:{number} unknown literal {token!r}")
        line = re.sub(r"`[^`]+`", lambda m: record(m, "literal"), line)
        line = words.sub(lambda m: record(m, terms[m[0]]), line)
        for m in SDK["WORD"].finditer(line):
            word = m[0]
            if word in FIXED:
                record(m, "name")
            elif word in EXTERNAL:
                record(m, "linked contract")
            elif word.casefold() in PROSE:
                record(m, "prose")
            else:
                errors.append(f"{DOC}:{number}:{m.start()+1} unclassified {word!r}")
    if errors:
        raise ValueError("\n".join(errors))


source = DOC.read_text()
audit(source, "--inventory" in sys.argv)
for bad in [source + "\nUnclassifiedConcept", source.replace("| G11 | Server", "| G11 | grant"),
            source.replace("The Server uses", "The server uses"), source.replace("`WatchChanges`", "`Watchchanges`")]:
    try:
        audit(bad)
    except ValueError:
        continue
    raise SystemExit("Accepted a broken hosting contract")
print("Checked thirteen hosting terms, ten requirements and four negative cases")
