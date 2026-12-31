"""The limits of the contract and the settings read from the environment."""

import dataclasses
import math
import os
import re

MAX_BODY_BYTES = 1048576
MAX_TEXTS = 256
# A request at the limit can be answered: ordinary prose of this many characters is analysed with every kind within the
# default time on two CPUs. One text may be the whole request.
MAX_TOTAL_CHARS = 20000
MAX_TEXT_CHARS = MAX_TOTAL_CHARS
MAX_TIMEOUT_MS = 120000
DEFAULT_TIMEOUT_MS = 30000
# The words pointed at by the caller, all the texts of a request together.
MAX_CANDIDATES = 4096

# A long text is read by the model in parts of so many tokens, the special ones included, which share so many.
PART_TOKENS = 512
PART_OVERLAP = 64
# The connections that a listener reads at one time, the seconds each has for its handshake and headers, and the
# bytes of its headers: little, so that silent peers do not hold the places and many peers do not fill the memory. A body takes memory, so fewer are read at one time; the last is the
# seconds a request has to be read whole.
CONNECTIONS = 256
HEAD_SECONDS = 3
HEAD_BYTES = 32768
READING = 32
READ_SECONDS = 10


# Variables that there is nothing to set with: one engine, and lists are files of a language module. Set, they are
# refused, so that nobody believes they are read.
REFUSED = ("RECOGNIZER_ENGINE", "RECOGNIZER_LISTS_DIR")


@dataclasses.dataclass(frozen=True)
class Settings:
    address: str
    health_address: str
    threads: int
    queue: int
    model_dir: str
    tls_cert_file: str | None
    tls_key_file: str | None
    tls_client_authority_file: str | None


def cpus(root="/sys/fs/cgroup"):
    """The CPUs the process may run on, fewer when its control group has a quota."""
    count = len(os.sched_getaffinity(0))
    # The quota and its period: one file in version 2 of the control groups, two in version 1.
    for files in (("cpu.max",), ("cpu/cpu.cfs_quota_us", "cpu/cpu.cfs_period_us")):
        try:
            values = []
            for name in files:
                with open(f"{root}/{name}", encoding="ascii") as f:
                    values += f.read().split()
            quota, period = (int(v) for v in values)
        except (OSError, ValueError):
            continue  # no such file, or "max": no quota
        if quota > 0 and period > 0:
            count = min(count, math.ceil(quota / period))
    return max(count, 1)


def split_address(value):
    """host:port, an IPv6 host in brackets; None when value is not one."""
    m = re.fullmatch(r"(?:\[([0-9A-Fa-f:.]+)\]|([^\[\]:/]*)):([0-9]{1,5})", value)
    if not m or not 0 < int(m[3]) <= 65535:
        return None
    return m[1] or m[2], int(m[3])


def parse(env):
    """The settings of env. An invalid value raises ValueError, naming the variable and never the value."""
    for name in REFUSED:
        if name in env:
            raise ValueError(f"{name}: not a variable of this recognizer")

    def address(name, default):
        value = env.get(name) or default
        if split_address(value) is None:
            raise ValueError(f"{name}: not an address with a port")
        return value

    def number(name, default, low, high):
        value = env.get(name)
        if not value:
            return default
        if not re.fullmatch(r"[0-9]{1,6}", value) or not low <= int(value) <= high:
            raise ValueError(f"{name}: not a whole number in the accepted range")
        return int(value)

    names = ("RECOGNIZER_TLS_CERT_FILE", "RECOGNIZER_TLS_KEY_FILE", "RECOGNIZER_TLS_CLIENT_CA_FILE")
    files = [env.get(name) or None for name in names]
    if any(files) and not all(files):
        missing = next(name for name, value in zip(names, files) if not value)
        raise ValueError(f"{missing}: the three TLS files go together")

    return Settings(
        address=address("RECOGNIZER_ADDRESS", "0.0.0.0:8090"),
        health_address=address("RECOGNIZER_HEALTH_ADDRESS", "0.0.0.0:8091"),
        threads=number("RECOGNIZER_THREADS", cpus(), 1, 1024),
        queue=number("RECOGNIZER_QUEUE", 16, 1, 256),
        model_dir=env.get("RECOGNIZER_MODEL_DIR") or "/model",
        tls_cert_file=files[0],
        tls_key_file=files[1],
        tls_client_authority_file=files[2],
    )
