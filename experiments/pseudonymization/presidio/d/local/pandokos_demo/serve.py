"""A wrapper of the stock app: GET /info and a body limit. Run as "pandokos_demo.serve:create_app()"."""
import hashlib
import os

from flask import abort, jsonify, request

import app as presidio_app  # the app.py of the service, in the working folder
import pandokos_demo.checked_model  # noqa: F401


def create_app():
    app = presidio_app.create_app()
    with open(os.environ["ANALYZER_CONF_FILE"], "rb") as f:
        config = hashlib.sha256(f.read()).hexdigest()
    info = {"engine": os.environ.get("ENGINE_VERSION", "dev"), "model": os.environ.get("MODEL_DIGEST", ""),
            "config": "sha256:" + config}

    @app.get("/info")
    def get_info():
        return jsonify(info)

    @app.before_request
    def limit():
        if (request.content_length or 0) > 1 << 20:
            abort(413)

    return app
