"""File-only entry point for the Web Worker running fixed Office actions."""

import json
from pathlib import Path

from .files import MAX_FILE, OfficeError
from .operations import ACTIONS, perform


def process(directory: str) -> str:
    root = Path(directory)
    with (root / "request.json").open(encoding="utf-8") as data:
        request = json.load(data)
    action = request["action"]
    input_extension, output_extension = ACTIONS[action]
    source = root / f"source{input_extension}" if input_extension else None
    output = root / f"output{output_extension or ''}"
    attachments = {key: root / value for key, value in request["attachments"].items()}
    try:
        state, summary, filename = perform(action, request["args"], source, request["name"], output, root, attachments)
        if filename and (not output.exists() or not 0 < output.stat().st_size <= MAX_FILE):
            raise OfficeError("成品超过文件存储上限。", "FILE_TOO_LARGE")
    except OfficeError as error:
        return json.dumps({"error": {"code": error.code, "message": str(error)}})
    return json.dumps({"status": state, "summary": summary, "filename": filename}, allow_nan=False)
