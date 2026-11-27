"""Run representative office operations using the published image's worker."""

import json
import os
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory

from docx import Document
from openpyxl import Workbook, load_workbook

from workbench_office_tools import server


def run_office_operation(root: Path, action: str, source: Path):
    directory = root / action
    directory.mkdir()
    (directory / "request.json").write_text(json.dumps({
        "action": action,
        "args": {},
        "source": str(source),
        "input_name": source.name,
    }), encoding="utf-8")
    subprocess.run(
        [sys.executable, "-m", "workbench_office_tools.runner"],
        cwd=directory,
        env={
            "PYTHONPATH": str(Path(server.__file__).resolve().parent.parent),
            "PYTHONDONTWRITEBYTECODE": "1",
            "LANG": "C.UTF-8",
            "PATH": "/usr/bin:/bin",
            "OPENBLAS_NUM_THREADS": "1",
        },
        check=True,
        timeout=90,
    )
    receipt = json.loads((directory / "receipt.json").read_text(encoding="utf-8"))
    assert receipt["status"] == "completed", (action, receipt)
    return directory / "output", receipt["result"]


def main():
    assert os.environ["OFFICE_TOOLS_VERSION"] == sys.argv[1]
    with TemporaryDirectory() as temporary:
        root = Path(temporary)
        word_file = root / "sample.docx"
        word = Document()
        word.add_paragraph("HaHaCode 办公节点验收")
        word.save(word_file)
        preview, result = run_office_operation(root, "render_docx_pdf", word_file)
        assert result["verified"]
        with preview.open("rb") as file:
            assert file.read(5) == b"%PDF-"
        print("Word-to-PDF preview passed")

        workbook_file = root / "sample.xlsx"
        workbook = Workbook()
        workbook.active.append([10])
        workbook.active.append([20])
        workbook.active.append(["=SUM(A1:A2)"])
        workbook.save(workbook_file)
        workbook.close()
        output, result = run_office_operation(root, "recalc_xlsx", workbook_file)
        assert result["formulas"] == result["calculated"] == 1
        for data_only, expected in ((True, 30), (False, "=SUM(A1:A2)")):
            with output.open("rb") as file:
                recalculated = load_workbook(file, read_only=True, data_only=data_only)
                try:
                    assert recalculated.active["A3"].value == expected
                finally:
                    recalculated.close()
        print("Excel formula recalculation passed")


if __name__ == "__main__":
    main()
