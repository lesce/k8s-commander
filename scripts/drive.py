#!/usr/bin/env python3
"""Drive k8s-commander (or any TUI) in a real PTY for manual/e2e checks.

Usage:
    python3 scripts/drive.py [-w WAIT] [-- env K8S_COMMANDER_KUBECTL=./bin/mock-kubectl ./bin/k8s-commander]

Renders the terminal output after WAIT seconds with ANSI stripped, then
quits the app. Used to eyeball real frames without a terminal.
"""
import fcntl
import os
import pty
import select
import struct
import sys
import termios
import time

ROWS, COLS = 40, 140


def main() -> None:
    args = sys.argv[1:]
    wait = 3.0
    if args and args[0] == "-w":
        wait = float(args[1])
        args = args[2:]
    if args and args[0] == "--":
        args = args[1:]

    pid, fd = pty.fork()
    if pid == 0:
        os.execvp(args[0], args)
    fcntl.ioctl(fd, termios.TIOCSWINSZ, struct.pack("HHHH", ROWS, COLS, 0, 0))

    out = b""
    deadline = time.time() + wait
    while time.time() < deadline:
        r, _, _ = select.select([fd], [], [], 0.1)
        if r:
            try:
                out += os.read(fd, 65536)
            except OSError:
                break
    try:
        if os.environ.get("KEYS"):
            time.sleep(0.3)
            os.write(fd, os.environ["KEYS"].encode())
            time.sleep(1.0)
        os.write(fd, b"q")
        time.sleep(0.4)
        while True:
            r, _, _ = select.select([fd], [], [], 0.2)
            if not r:
                break
            chunk = os.read(fd, 65536)
            if not chunk:
                break
            out += chunk
    except OSError:
        pass
    os.close(fd)
    try:
        os.waitpid(pid, 0)
    except ChildProcessError:
        pass
    sys.stdout.buffer.write(out)


if __name__ == "__main__":
    main()
