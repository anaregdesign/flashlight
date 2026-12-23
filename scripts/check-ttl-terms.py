"""Check all Document TTL terms against their definitions and uses."""
from pathlib import Path
import re
import runpy
import sys
import unicodedata

ROOT = Path(__file__).resolve().parents[1]
DOC = ROOT / "docs/document-ttl.md"
SDK = runpy.run_path(str(ROOT / "scripts/check-client-contract.py"))
# Literals include exact model and implementation identifiers.
LITERALS = set("""
-62135596800000000 12e0964 253402300799999999 Attempt.now Candidate
Collector.Pass Cursor Document.expire_time Document.updated Eligible
FLASHLIGHT_TTL_COLLECTIONS='["sessions"]' Metadata.deadline Metadata.selected
Projection.obligations Put.expire_time Scope Scope.enabled Scope.policy
Store.TTLCollectors Stored.marker direct.Config.CollectTTL hitchstore.Initialize
page update_time
""".split())
# Terms with a definition in a linked contract.
INHERITED = set("""
Apply BatchGet Change Collection Collections Delete Direct Document Documents
Drain Flashlight Go Hitch ID Keyspace Lean Namespace Namespaces Put Reads
Runtime Server Timestamp Close Camp Task Worker Workers Receiver Receivers RPC
pool pools MiB
registration
application asynchronous atomic bytes caller
change Guard delete callers check commit conditional configuration data decision dedicated deletes
delivery feed field guard guarded guards history hosting identifier index indexes
initialization key keys live manifest mask metadata mutations operation operations
outcome package patch plan primary publication read reads record records replay
replica revision revisions rows stale storage submission submissions synchronous
time timestamp transaction unknown update updates validation writers
""".split())
# Ordinary English grammar, inflections and descriptions within the contract.
PROSE = SDK["PROSE"] | set("""
apply collection absolute adds admissible advance against all allow allows also assuming
assumptions attempt available back beginning below block bounded broker budget
business callback candidate case checked cleanup clear clearing clears clock
closed collector collectors compare comparisons complete confirmed consume
consumed continuation continue continues control controls creates current
cursor deadline decisions defeat defeats define deletion deny deployment
design did different disabled disables discard disposable disposal distinct
documentttl due durable earliest early eligibility eligible emit empty enable
enabled encoding end enough enrolled enrollment equals establish even eventual
evidence exact exactly example exceed exclusive expired expose fail failure
fair fence fencing finds first following format full future generation give
gives guarantee guaranteed have hint hints holding identifies if implementing
include including inclusive ineligible insert inserts installation
installations invalidate issue issuer keep lag last latency leading leave
limit links list loaded long lookup loop manual marker microsecond
microseconds migration mismatch mismatched mixed most must names needs new
next nonempty nothing now obligation obligations observation old omitted
omitting only opt optional ordinary other outstanding overflow owns page pages
pass passes past pending per performs permissible permits persistent physical
plus point policy positive present prior product-specific proofs proposal
proposed provision query range reclaiming recreating refer reference
registered rejected relevant remain remaining remove renewal repeated replace
replacement require requirement requirements restart restore resume retaining
return reuse rolled rotate running sample schedule scheduling sdk second
seconds see seeing seek selected selection selects serial serialize set share
sign signed size snapshot so some source specified stable startup still stops
strict strictly sub-microsecond submit submitting supplying suppresses take
taking ten terms there timeout together too took transfer trusted ttl tuple
unchanged under uninterrupted unit unix unselected until untouched update_time
upper value verification version very visits walk wake wakes whether whole would yield
scan
closing
hosted
join
standalone
schedules
transient
completion completions enables framing least maximum otherwise registering reserves
tasks workers zero
""".split())


def check(text, inventory=False):
    sections = re.split(r"^\*\*(TTL-0\d)\*\* ", text, flags=re.M)
    if sections[1::2] != [f"TTL-0{i}" for i in range(1, 5)]:
        raise ValueError("Missing, duplicate or reordered TTL requirement")
    terms = {}
    for ident, term, definition, refs in re.findall(r"^\| (DT\d+) \| (.*?) \| (.*?) \| (.*?) \|$", text, re.M):
        if ident in terms.values() or term.casefold() in {t.casefold() for t in terms} or not definition or not refs:
            raise ValueError(f"Empty or duplicate definition {ident}")
        if not re.search(r"\b" + re.escape(term) + r"\b", " ".join(sections[2::2])):
            raise ValueError(f"Missing use of {term} in TTL requirements")
        terms[term] = ident
    if set(terms.values()) != {f"DT{i:02d}" for i in range(1, 15)}:
        raise ValueError("Missing Document TTL term")
    names = "|".join(map(re.escape, sorted(terms, key=len, reverse=True)))
    tokens = re.compile(r"`[^`]+`|\]\([^)]+\)|\b(?:DT\d+|FN\d+|[AD]\d+|TTL-\d+|\d+)\b|\b(?:" + names + r")\b|[\w]+(?:-[\w]+)*")
    for number, line in enumerate(text.splitlines(), 1):
        if unicodedata.normalize("NFKC", line) != line:
            raise ValueError(f"{DOC}:{number} use normal spelling")
        for match in tokens.finditer(line):
            token = match[0]
            where = f"{DOC}:{number}:{match.start()+1}"
            if token == "Ttl":
                raise ValueError(f"{where} use Document TTL")
            if token in terms:
                category = terms[token]
            elif token.startswith("`"):
                if token[1:-1] not in LITERALS:
                    raise ValueError(f"{where} unrecognized literal {token}")
                category = "literal"
            elif token.startswith("](") or re.fullmatch(r"DT\d+|FN\d+|[AD]\d+|TTL-\d+|\d+", token):
                category = "reference or quantity"
            elif token in INHERITED:
                category = "linked contract"
            elif token.casefold() in PROSE:
                category = "ordinary prose"
            else:
                raise ValueError(f"{where} unclassified {token!r}, define or correct it")
            if inventory:
                print(f"{where}\t{token}\t{category}")


source = DOC.read_text()
check(source, "--inventory" in sys.argv)
for bad in (source + "\nUnknownTerm", source.replace("| DT01 | Document TTL", "| DT01 | scope"),
            source.replace("`Document.expire_time`", "`Document.expiry_time`"),
            source.replace("| DT14 |", "| DT13 |"),
            source.replace("Document TTL", "Document Ttl", 1)):
    try:
        check(bad)
    except ValueError:
        continue
    raise SystemExit("Accepted a broken Document TTL glossary")
print("Checked fourteen Document TTL terms, four requirements and five negative cases")
