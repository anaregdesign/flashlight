"""Check terms shared by the Apply, delivery and admission contracts."""

from pathlib import Path
import re
import unicodedata

DOCS = Path(__file__).resolve().parents[1] / "docs"
SPEC = "storage-contracts.md"
REFERENCES = ("database-design.md", "changes.md", "governor.md")
# Connective prose and API context permitted in the three normative clauses.
# Domain vocabulary and exact identifiers come from the Glossary.
PROSE = set("""
admission against before calling contradictory does during either enforce entire
equals establishes every exceed existing failure fresh go handler has if
initialization keep leaves longer missing never on only preparation read recheck
reject remains reports retry sdk server start submissions there three through
timestamps total unhealthy up valid validate validates verifies wall without
""".split())


def normalized(term):
    return re.sub(r"[-\s]+", " ", unicodedata.normalize("NFKC", term).casefold())


def check(spec):
    terms = {}
    ids = set()
    vocabulary = PROSE.copy()
    for heading in ("Glossary", "Apply", "Delivery", "Admission", "Verification"):
        if spec.count(f"## {heading}\n") != 1:
            raise ValueError(f"{SPEC}: missing or duplicate section {heading}")
    table = spec.split("## Glossary\n")[1].split("## Apply\n")[0]
    for row in table.strip().splitlines()[2:]:
        key, term, meaning, lean, go, avoid = (s.strip() for s in row.strip("|").split("|"))
        if not all((key, term, meaning, lean, go, avoid)) or key in ids:
            raise ValueError(f"{SPEC}: incomplete or duplicate entry {row}")
        ids.add(key)
        for name in (term, avoid):
            if normalized(name) in terms:
                raise ValueError(f"{SPEC}: duplicate term {name}")
            terms[normalized(name)] = term
        vocabulary.update(re.findall(r"\w+", f"{term} {meaning} {lean} {go}".casefold()))

    start = spec.index("## Apply\n")
    clauses = spec[start:spec.index("## Verification\n")]
    for term in set(terms.values()):
        if not re.search(rf"\b{re.escape(term)}\b", clauses):
            raise ValueError(f"{SPEC}: unused term {term}")
    first = spec[:start].count("\n") + 1
    for number, line in enumerate(clauses.splitlines(), first):
        for word in re.findall(r"\w+", line):
            if word.casefold() not in vocabulary:
                raise ValueError(f"{SPEC}:{number}: unregistered word {word}")

    for name in (SPEC, *REFERENCES):
        text = spec if name == SPEC else (DOCS / name).read_text()
        if name != SPEC and SPEC not in text:
            raise ValueError(f"{name}: missing link to {SPEC}")
        for number, line in enumerate(text.splitlines(), 1):
            if name == SPEC and line.startswith("| "):
                line = line.rsplit("|", 2)[0]  # Exclude the Avoid column.
            prose = re.sub(r"`[^`]+`", "", unicodedata.normalize("NFKC", line))
            for spelling, term in terms.items():
                pattern = r"\b" + r"[-\s]+".join(spelling.split()) + r"\b"
                for match in re.finditer(pattern, prose, re.I):
                    heading = line.startswith("#") and match.group() == term.capitalize()
                    if match.group() != term and not heading:
                        raise ValueError(f"{name}:{number}: {match.group()!r}, use {term!r}")
    return len(ids)


if __name__ == "__main__":
    spec = (DOCS / SPEC).read_text()
    if set(DOCS.glob("*-contracts.md")) != {DOCS / SPEC}:
        raise ValueError("Register each new contract document before checking terminology")
    print(f"Checked {check(spec)} storage contract terms")
    # Keep literal API names intact, even if their spelling differs from prose.
    check(spec + "\n`AckChanges` and `ACK`\n")
    for old, new, expected in (
        ("## Apply\n", "## Apply\nwidget\n", "unregistered word"),
        ("## Verification\n", "## Verification\nuncertain Apply outcome\n", "use 'unknown commit outcome'"),
        ("| D1 | document key", "| D1 | revision", "duplicate term"),
    ):
        try:
            check(spec.replace(old, new, 1))
        except ValueError as error:
            if expected not in str(error):
                raise
        else:
            raise ValueError(f"Missed terminology fault {new}")
