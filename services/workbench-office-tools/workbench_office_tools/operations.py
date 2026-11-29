"""Structured actions available to the workbench tool service."""

import json
from pathlib import Path, PurePosixPath
import shutil
import zipfile

from .files import MAX_FILE, MAX_ZIP_FILES, OfficeError, checked_zip, file_name

ACTIONS = {
    "create_docx": (None, ".docx"), "read_docx": (".docx", None), "edit_docx": (".docx", ".docx"),
    "batch_edit_docx": (".zip", ".zip"),
    "render_docx_pdf": (".docx", ".pdf"),
    "recalc_xlsx": (".xlsx", ".xlsx"),
    "create_xlsx": (None, ".xlsx"), "read_xlsx": (".xlsx", None), "edit_xlsx": (".xlsx", ".xlsx"),
    "create_pptx": (None, ".pptx"), "template_pptx": (".pptx", ".pptx"),
    "read_pptx": (".pptx", None), "edit_pptx": (".pptx", ".pptx"),
}


def batch_edit_docx(source: Path, output: Path, directory: Path, args: dict) -> tuple[str, dict]:
    from .word import edit_docx, validate_edits

    edits = validate_edits(args)
    files = []
    succeeded = skipped = failed = 0
    with checked_zip(source, ".zip") as archive, zipfile.ZipFile(output, "w", zipfile.ZIP_DEFLATED) as result:
        manifest_name = "workbench-result.json"
        taken = {name.casefold() for name in archive.namelist()}
        while manifest_name.casefold() in taken:
            manifest_name = "_" + manifest_name
        for index, entry in enumerate(archive.infolist()):
            name = entry.filename
            if entry.is_dir():
                result.writestr(name, b"")
                continue
            if PurePosixPath(name).suffix.lower() != ".docx":
                with archive.open(entry) as before, result.open(name, "w") as after:
                    shutil.copyfileobj(before, after)
                skipped += 1
                files.append({"name": name, "status": "skipped"})
                continue
            original, edited = directory / f"source-{index}", directory / f"edited-{index}"
            with archive.open(entry) as before, original.open("wb") as after:
                shutil.copyfileobj(before, after)
            detail = {"name": name}
            try:
                if original.stat().st_size > MAX_FILE:
                    raise OfficeError("单个 Word 文件过大。", "FILE_TOO_LARGE")
                operation = edit_docx(original, edited, edits)
            except OfficeError as exc:
                status = "skipped" if exc.code == "NO_MATCH" else "failed"
                if status == "failed":
                    failed += 1
                else:
                    skipped += 1
                detail.update(status=status, message=str(exc))
                result.write(original, arcname=name)
            else:
                succeeded += 1
                detail.update(status="completed", **operation)
                result.write(edited, arcname=name)
            finally:
                original.unlink(missing_ok=True)
                edited.unlink(missing_ok=True)
            files.append(detail)
        summary = {"succeeded": succeeded, "skipped": skipped, "failed": failed, "files": files, "verified": succeeded > 0}
        if succeeded == 0:
            summary["error"] = "NO_DOCUMENTS_CHANGED"
            summary["message"] = "压缩包中没有成功修改的 Word 文件。"
            return "failed", summary
        if len(archive.infolist()) < MAX_ZIP_FILES:
            result.writestr(manifest_name, json.dumps(summary, ensure_ascii=False).encode())
    with checked_zip(output, ".zip"):
        pass
    return ("partial" if failed or skipped else "completed"), summary


def perform(action: str, args: dict, source: Path | None, input_name: str, output: Path, directory: Path, images: dict[str, Path] | None = None):
    if action == "create_docx":
        from .word import create_docx

        result, name = create_docx(args, output)
    elif action == "create_xlsx":
        from .xlsx import create_xlsx

        result, name = create_xlsx(args, output)
    elif action == "create_pptx":
        from .pptx import create_pptx

        result, name = create_pptx(args, output)
    elif action == "template_pptx":
        from .pptx import create_pptx

        result, name = create_pptx(args, output, source)
    elif action == "read_docx":
        from .word import read_docx

        return "completed", read_docx(source, args), None
    elif action == "read_xlsx":
        from .xlsx import read_xlsx

        return "completed", read_xlsx(source, args), None
    elif action == "read_pptx":
        from .pptx import read_pptx

        return "completed", read_pptx(source, args), None
    elif action == "render_docx_pdf":
        from .render import render_docx_pdf

        result = render_docx_pdf(source, output, directory)
        name = file_name(f"{Path(input_name).stem}.pdf", ".pdf")
    elif action == "edit_docx":
        from .word import edit_docx, validate_edits

        result = edit_docx(source, output, validate_edits(args))
        name = file_name(args.get("name") or input_name, ".docx")
        if not all(result["replacements"]):
            return "partial", result, name
    elif action == "recalc_xlsx":
        from .calc import recalculate

        result = recalculate(source, output, directory)
        name = file_name(args.get("name") or input_name, ".xlsx")
        if result["formula_errors"]:
            return "partial", result, name
    elif action == "edit_xlsx":
        from .xlsx import edit_xlsx

        result = edit_xlsx(source, output, args)
        name = file_name(args.get("name") or input_name, ".xlsx")
    elif action == "edit_pptx":
        from .pptx import edit_pptx

        result = edit_pptx(source, output, args, images or {})
        name = file_name(args.get("name") or input_name, ".pptx")
        if result.get("unmatched"):
            if not (any(result["replacements"]) or args.get("add_slides") or args.get("remove_slides") or args.get("replace_images")):
                raise OfficeError("没有找到待替换的内容。", "NO_MATCH")
            return "partial", result, name
    elif action == "batch_edit_docx":
        name = file_name(args.get("name") or f"{Path(input_name).stem}-已修改.zip", ".zip")
        status, result = batch_edit_docx(source, output, directory, args)
        return status, result, name if status != "failed" else None
    else:
        raise OfficeError("未知办公操作。", "INVALID_ARGUMENT")
    return "completed", result, name
