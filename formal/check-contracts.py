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


def check_spelling(name, text, terms):
    for number, line in enumerate(text.splitlines(), 1):
        if name == SPEC and line.startswith("| "):
            line = line.rsplit("|", 2)[0]  # Exclude the Avoid column.
        prose = re.sub(r"`[^`]+`", " ", line)
        # Locate candidates using normalized text, but compare and report
        # the exact source span. A ligature can expand to several letters.
        parts = [unicodedata.normalize("NFKC", char) for char in prose]
        offsets = [index for index, part in enumerate(parts) for _ in part]
        folded = "".join(parts)
        for spelling, term in terms.items():
            pattern = r"\b" + r"[-\s]+".join(spelling.split()) + r"\b"
            for match in re.finditer(pattern, folded, re.I):
                start = offsets[match.start()]
                original = prose[start:offsets[match.end() - 1] + 1]
                heading = re.fullmatch(r"#+\s+", prose[:start])
                if original == term or (heading and original == term[0].upper() + term[1:]):
                    continue
                raise ValueError(f"{name}:{number}: {original!r}, use {term!r}")


def check(spec, references=None):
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

    check_spelling(SPEC, spec, terms)
    if references is None:
        references = {name: (DOCS / name).read_text() for name in REFERENCES}
    for name, text in references.items():
        if SPEC not in text:
            raise ValueError(f"{name}: missing link to {SPEC}")
        check_spelling(name, text, terms)
    return len(ids)


if __name__ == "__main__":
    spec = (DOCS / SPEC).read_text()
    if set(DOCS.glob("*-contracts.md")) != {DOCS / SPEC}:
        raise ValueError("Register each new contract document before checking terminology")
    print(f"Checked {check(spec)} storage contract terms")
    # Keep literal API names intact, even if their spelling differs from prose.
    def example(line):
        return check(spec, {"example.md": f"[contracts]({SPEC})\n{line}"})

    example("## Delivery\n## ACK\n`AckChanges`")
    for line in ("An ＡＣＫ advances the cursor.", "## Ack"):
        try:
            example(line)
        except ValueError as error:
            if "example.md:2:" not in str(error) or "use 'ACK'" not in str(error):
                raise
        else:
            raise ValueError(f"Missed noncanonical ACK spelling in {line}")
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
