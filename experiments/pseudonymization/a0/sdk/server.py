"""The local server of trial A0: it answers /<name>/... with the stream <name>.sse of the folder, in small chunks.

    python3 server.py FOLDER PORT
"""
import sys
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path

FOLDER = Path(sys.argv[1])


class Handler(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.0"

    def do_POST(self):
        self.rfile.read(int(self.headers.get("content-length", 0)))
        name = self.path.split("/")[1]
        body = (FOLDER / (Path(name).name + ".sse")).read_bytes()
        self.send_response(200)
        self.send_header("content-type", "text/event-stream")
        self.end_headers()
        for at in range(0, len(body), 997):
            self.wfile.write(body[at:at + 997])

    def log_message(self, *args):
        pass


ThreadingHTTPServer(("127.0.0.1", int(sys.argv[2])), Handler).serve_forever()
