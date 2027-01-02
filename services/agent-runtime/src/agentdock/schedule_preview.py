"""Preview AgentDock cron occurrences or model one scheduler poll offline."""

import argparse
import json
import re
from dataclasses import dataclass
from datetime import UTC, datetime, timedelta
from zoneinfo import ZoneInfo, ZoneInfoNotFoundError

_MINUTE = timedelta(minutes=1)
_BOUNDS = ((0, 59), (0, 23), (1, 31), (1, 12), (0, 7))
_MAX_COUNT = 100
_INTEGER = re.compile(r"[+-]?[0-9]+")
_TIMESTAMP = re.compile(
    r"[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}"
    r"(?:\.[0-9]+)?(?:Z|[+-](?:[01][0-9]|2[0-3]):[0-5][0-9])"
)


def _number(value: str) -> int:
    if not _INTEGER.fullmatch(value):
        raise ValueError("invalid number, range, or step")
    return int(value)


def _parse_field(field: str, minimum: int, maximum: int) -> frozenset[int]:
    values = set()
    for part in field.split(","):
        value, step_separator, stride = part.partition("/")
        step = _number(stride) if step_separator else 1
        if not 1 <= step <= 60:
            raise ValueError("invalid number, range, or step")

        low, high = minimum, maximum
        if value != "*":
            start, range_separator, end = value.partition("-")
            low = _number(start)
            if range_separator:
                high = _number(end)
            elif not step_separator:
                high = low
        if not minimum <= low <= high <= maximum:
            raise ValueError("invalid number, range, or step")
        values.update(range(low, high + 1, step))
    return frozenset(values)


def _as_utc(value: datetime) -> datetime:
    if value.utcoffset() is None:
        raise ValueError("timestamp requires an explicit offset")
    return value.astimezone(UTC)


def _timestamp(value: str) -> datetime:
    if not _TIMESTAMP.fullmatch(value):
        raise argparse.ArgumentTypeError("expected an RFC 3339 timestamp with an explicit offset")
    try:
        return _as_utc(datetime.fromisoformat(value))
    except (ValueError, OverflowError) as error:
        raise argparse.ArgumentTypeError(str(error)) from error


def _format_utc(value: datetime) -> str:
    return value.isoformat().removesuffix("+00:00") + "Z"


def _search_limit(start: datetime) -> datetime:
    year = start.year + 8
    if year > datetime.max.year:
        raise ValueError("timestamp is outside the supported eight-year search window")
    # Go AddDate normalizes February 29 to March 1 in a non-leap target year.
    try:
        return start.replace(year=year)
    except ValueError:
        return start.replace(year=year, month=3, day=1)


@dataclass(frozen=True)
class CronSchedule:
    zone: ZoneInfo
    minutes: frozenset[int]
    hours: frozenset[int]
    days: frozenset[int]
    months: frozenset[int]
    weekdays: frozenset[int]
    either_day: bool

    @classmethod
    def parse(cls, expression: str, timezone: str) -> "CronSchedule":
        if not timezone or timezone == "Local":
            raise ValueError("cron requires an explicit IANA time zone")
        try:
            zone = ZoneInfo(timezone)
        except (ZoneInfoNotFoundError, ValueError) as error:
            raise ValueError(f"invalid IANA time zone {timezone!r}") from error

        fields = expression.split()
        if len(fields) != 5 or len(expression.encode("utf-8")) > 256:
            raise ValueError("cron requires five numeric fields")
        parsed = []
        for position, (field, bounds) in enumerate(zip(fields, _BOUNDS), 1):
            try:
                parsed.append(_parse_field(field, *bounds))
            except ValueError as error:
                raise ValueError(f"cron field {position}: {error}") from error
        minutes, hours, days, months, weekdays = parsed
        if 7 in weekdays:
            weekdays = weekdays | {0}
        either_day = not fields[2].startswith("*") and not fields[4].startswith("*")
        return cls(zone, minutes, hours, days, months, weekdays, either_day)

    def matches(self, instant: datetime) -> bool:
        local = _as_utc(instant).astimezone(self.zone)
        return self._matches_local(local)

    def _matches_local(self, local: datetime) -> bool:
        if local.minute not in self.minutes or local.hour not in self.hours or local.month not in self.months:
            return False
        day = local.day in self.days
        weekday = (local.weekday() + 1) % 7 in self.weekdays
        return (day or weekday) if self.either_day else (day and weekday)

    def next_after(self, instant: datetime) -> datetime:
        """Return the first matching absolute minute strictly after the instant."""
        try:
            candidate = _as_utc(instant).replace(second=0, microsecond=0) + _MINUTE
            limit = _search_limit(candidate)
            while candidate < limit:
                # Scan absolute minutes as the Go scheduler does, preserving gap and fold behavior.
                if self._matches_local(candidate.astimezone(self.zone)):
                    return candidate
                candidate += _MINUTE
        except OverflowError as error:
            raise ValueError("timestamp is outside the supported search window") from error
        raise ValueError("cron has no occurrence in the next eight years")


def preview_tick(schedule: CronSchedule, due: datetime, tick: datetime, *,
                 misfire: str = "catch_up", overlap: str = "allow", active_run: bool = False) -> dict:
    """Model cursor advancement for one poll, assuming the supplied state is current."""
    if misfire not in {"skip", "catch_up"}:
        raise ValueError("misfire must be skip or catch_up")
    if overlap not in {"allow", "skip"}:
        raise ValueError("overlap must be allow or skip")
    due, tick = _as_utc(due), _as_utc(tick)
    if due.second or due.microsecond or not schedule.matches(due):
        raise ValueError("due timestamp must be a matching cron minute")
    if due > tick:
        return {"outcome": "not_due", "next_at": _format_utc(due)}

    missed = misfire == "skip" and tick - due >= _MINUTE
    following = schedule.next_after(tick if missed else due)
    if missed:
        outcome = "misfire"
    elif overlap == "skip" and active_run:
        outcome = "overlap"
    else:
        outcome = "eligible"
    return {"outcome": outcome, "next_at": _format_utc(following)}


def _preview_occurrences(schedule: CronSchedule, after: datetime, count: int) -> list[dict[str, str]]:
    occurrences = []
    for _ in range(count):
        after = schedule.next_after(after)
        occurrences.append({
            "utc": _format_utc(after),
            "local": after.astimezone(schedule.zone).isoformat(),
        })
    return occurrences


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("cron", help="five-field numeric cron expression")
    parser.add_argument("timezone", help="IANA time zone name")
    mode = parser.add_mutually_exclusive_group()
    mode.add_argument("--after", type=_timestamp, help="exclusive start timestamp, defaults to now")
    mode.add_argument("--tick", type=_timestamp, help="timestamp of a simulated scheduler poll")
    parser.add_argument("--count", type=int, choices=range(1, _MAX_COUNT + 1), metavar="1..100")
    parser.add_argument("--due", type=_timestamp, help="stored occurrence cursor for a simulated poll")
    parser.add_argument("--misfire", choices=("catch_up", "skip"))
    parser.add_argument("--overlap", choices=("allow", "skip"))
    parser.add_argument("--active-run", action="store_true", help="assume a prior run is queued or running")
    args = parser.parse_args()

    if args.tick is not None:
        if args.due is None or args.count is not None:
            parser.error("--tick requires --due and cannot be combined with --count")
    elif args.due is not None or args.misfire or args.overlap or args.active_run:
        parser.error("--due, --misfire, --overlap, and --active-run require --tick")

    try:
        schedule = CronSchedule.parse(args.cron, args.timezone)
        if args.tick is not None:
            result = preview_tick(
                schedule, args.due, args.tick, misfire=args.misfire or "catch_up",
                overlap=args.overlap or "allow", active_run=args.active_run,
            )
        else:
            result = {"occurrences": _preview_occurrences(
                schedule, args.after or datetime.now(UTC), args.count or 5,
            )}
    except (ValueError, OverflowError) as error:
        parser.error(str(error))
    print(json.dumps(result, indent=2))


if __name__ == "__main__":
    main()
