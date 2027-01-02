"""Verify saved research citations and render a report as Markdown."""

import argparse
import re
from pathlib import Path

from .research import is_batch_report, read_report, save_report, verify_report_payload


def literal_block(text: str) -> str:
    """Render report text literally, including Markdown and HTML characters."""
    longest = max((len(match.group()) for match in re.finditer(r"`+", text)), default=0)
    fence = "`" * max(3, longest + 1)
    return f"{fence}text\n{text}\n{fence}"


def render_evidence(evidence: list[dict]) -> list[str]:
    if not evidence:
        return ["No matching evidence."]
    sections = []
    for number, entry in enumerate(evidence, 1):
        location = f'{entry["source"]}:{entry["start_line"]}-{entry["end_line"]}'
        sections.extend((f"### Evidence {number}", literal_block(location),
                         literal_block(entry["text"])))
    return sections


def render_report(report: Path, sources: list[Path], *, report_format: str = "json") -> str:
    payload = read_report(report, report_format)
    verify_report_payload(payload, sources, report_format=report_format, allow_empty=True)

    sections = ["# AgentDock research report"]
    if is_batch_report(payload):
        for number, brief in enumerate(payload, 1):
            sections.extend((f"## Query {number}", literal_block(brief["query"])))
            sections.extend(render_evidence(brief["evidence"]))
    else:
        evidence = payload["evidence"] if isinstance(payload, dict) else payload
        if isinstance(payload, dict) and "summary" in payload:
            summary = payload["summary"]
            if not isinstance(summary, str):
                raise ValueError("report summary must be text")
            if summary.strip():
                if not evidence:
                    raise ValueError("report summary requires evidence")
                sections.extend(("## Model summary", literal_block(summary)))
        sections.extend(render_evidence(evidence))
    return "\n\n".join(sections) + "\n"


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("report", type=Path)
    parser.add_argument("sources", nargs="+", type=Path, help="original source files")
    parser.add_argument("--format", choices=("json", "jsonl"), default="json")
    parser.add_argument("--output", type=Path, help="write Markdown to a new file")
    args = parser.parse_args()
    try:
        markdown = render_report(args.report, args.sources, report_format=args.format)
        if args.output is None:
            print(markdown, end="")
        else:
            save_report(args.output, markdown)
    except (OSError, ValueError) as error:
        parser.error(str(error))


if __name__ == "__main__":
    main()
