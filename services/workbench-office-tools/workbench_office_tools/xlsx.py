"""Structured Excel operations shared by the browser and service."""

from contextlib import contextmanager
from copy import copy
import math
from pathlib import Path
import re
import warnings
from xml.etree import ElementTree

from openpyxl import Workbook, load_workbook
from openpyxl.cell.cell import MergedCell
from openpyxl.styles.numbers import is_timedelta_format
from openpyxl.utils.cell import coordinate_to_tuple, range_boundaries
from openpyxl.utils.datetime import from_excel
from openpyxl.utils.exceptions import InvalidFileException

from .files import OfficeError, checked_zip, file_name, object_list, plain_text

CELL = re.compile(r"^[A-Z]{1,3}[1-9][0-9]{0,6}$")
INVALID_SHEET = re.compile(r"[\\*?:/\[\]]")
MAX_CELLS = 100_000
MAX_WORKBOOK_CELLS = 100_000
MAX_WORKBOOK_SHEETS = 64
MAX_SHARED_STRINGS = 100_000
MAX_STYLES = 10_000
MAX_READ_CELLS = 2000


def checked_cell(value: object) -> str:
    if not isinstance(value, str) or not CELL.fullmatch(value):
        raise OfficeError("单元格地址无效。", "INVALID_ARGUMENT")
    row, column = coordinate_to_tuple(value)
    if row > 1_048_576 or column > 16_384:
        raise OfficeError("单元格超出 Excel 范围。", "INVALID_ARGUMENT")
    return value


def checked_range(span: object) -> tuple[int, int, int, int]:
    if not isinstance(span, str) or len(span) > 32:
        raise OfficeError("单元格范围无效。", "INVALID_ARGUMENT")
    try:
        col1, row1, col2, row2 = range_boundaries(span)
    except ValueError as exc:
        raise OfficeError("单元格范围无效。", "INVALID_ARGUMENT") from exc
    if any(value is None for value in (col1, row1, col2, row2)):
        raise OfficeError("请输入明确的范围，例如 A1:D20。", "INVALID_ARGUMENT")
    if not 1 <= col1 <= col2 <= 16_384 or not 1 <= row1 <= row2 <= 1_048_576:
        raise OfficeError("单元格范围超出 Excel 边界或起止顺序无效。", "INVALID_ARGUMENT")
    return col1, row1, col2, row2


def cell_value(value: object):
    if isinstance(value, str):
        return plain_text(value, 32_767)
    if value is None or isinstance(value, bool):
        return value
    if isinstance(value, (int, float)) and abs(value) <= 1e308 and math.isfinite(value):
        return value
    raise OfficeError("单元格数据类型无效。", "INVALID_ARGUMENT")


def set_cell(cell, change: dict) -> None:
    if isinstance(cell, MergedCell):
        raise OfficeError("合并区域只支持修改左上角的单元格。", "INVALID_ARGUMENT")
    if "value" in change:
        cell.value = cell_value(change["value"])
    if "format" in change:
        cell.number_format = plain_text(change["format"], 255, empty=False)
    if "bold" in change:
        if type(change["bold"]) is not bool:
            raise OfficeError("bold 需要是布尔值。", "INVALID_ARGUMENT")
        font = copy(cell.font)
        font.bold = change["bold"]
        cell.font = font


@contextmanager
def open_xlsx(source: Path, **options):
    with source.open("rb") as handle:
        try:
            workbook = load_workbook(handle, **options)
        except InvalidFileException as exc:
            raise OfficeError("Excel 工作簿结构无效。") from exc
        try:
            yield workbook
        finally:
            workbook.close()


def verify_xlsx(output: Path, expected: dict) -> None:
    with checked_zip(output, ".xlsx"):
        pass
    with open_xlsx(output, read_only=not expected, keep_links=False, rich_text=True) as reloaded:
        for (sheet, coord), (value, num_format, bold) in expected.items():
            cell = reloaded[sheet][coord]
            actual_bold = bool(cell.font and cell.font.b)
            if (cell.value, cell.number_format, actual_bold) != (value, num_format, bold):
                raise OfficeError("保存后无法核对单元格修改。", "VERIFY_FAILED")


def count_xml_items(archive, entry, item_name: str, limit: int, message: str) -> int:
    count = 0
    parents = []
    try:
        with archive.open(entry) as document:
            for event, element in ElementTree.iterparse(document, events=("start", "end")):
                if event == "start":
                    parents.append(element)
                    continue
                if element.tag.rsplit("}", 1)[-1] == item_name:
                    count += 1
                    if count > limit:
                        raise OfficeError(message, "FILE_TOO_LARGE")
                if len(parents) > 1:
                    parents[-2].remove(element)
                parents.pop()
    except ElementTree.ParseError as exc:
        raise OfficeError("Excel 文件 XML 结构无效。") from exc
    return count


def xlsx_resource_budget(source: Path) -> int:
    """Bound normal-mode Excel loading before openpyxl allocates workbook objects."""
    workbook_cost = 0
    with checked_zip(source, ".xlsx") as archive:
        entries = [(entry, entry.filename.casefold()) for entry in archive.infolist()]
        worksheets = [
            entry for entry, name in entries
            if name.startswith("xl/worksheets/") and name.endswith(".xml") and "/_rels/" not in name
        ]
        worksheet_count = len(worksheets)
        if worksheet_count > MAX_WORKBOOK_SHEETS:
            raise OfficeError("工作表数量超过浏览器处理上限。", "FILE_TOO_LARGE")
        if not worksheets:
            raise OfficeError("Excel 文件不包含可读取的工作表。")

        for entry, name in entries:
            if name == "xl/sharedstrings.xml":
                count_xml_items(archive, entry, "si", MAX_SHARED_STRINGS, "共享字符串数量超过浏览器处理上限。")
            elif name == "xl/styles.xml":
                count_xml_items(archive, entry, "xf", MAX_STYLES, "单元格样式数量超过浏览器处理上限。")

        for worksheet in worksheets:
            cell_count = 0
            row_count = 0
            parents = []
            try:
                with archive.open(worksheet) as document:
                    for event, element in ElementTree.iterparse(document, events=("start", "end")):
                        if event == "start":
                            parents.append(element)
                            continue
                        tag = element.tag.rsplit("}", 1)[-1]
                        if tag == "c":
                            cell_count += 1
                        elif tag == "row":
                            row_count += 1
                        elif tag == "mergeCell":
                            reference = element.attrib.get("ref", "")
                            col1, row1, col2, row2 = checked_range(reference)
                            workbook_cost += (col2 - col1 + 1) * (row2 - row1 + 1)
                        if len(parents) > 1:
                            parents[-2].remove(element)
                        parents.pop()
            except ElementTree.ParseError as exc:
                raise OfficeError("Excel 工作表 XML 结构无效。") from exc

            workbook_cost += max(cell_count, row_count)
            if workbook_cost > MAX_WORKBOOK_CELLS:
                raise OfficeError("工作簿单元格或合并区域数量超过浏览器处理上限。", "FILE_TOO_LARGE")
    return workbook_cost


def create_xlsx(args: dict, output: Path) -> tuple[dict, str]:
    name = file_name(args.get("name") or "工作簿.xlsx", ".xlsx")
    workbook = Workbook()
    workbook.remove(workbook.active)
    cells = 0
    sheets = object_list(args.get("sheets"), 32)
    for sheet in sheets:
        title = plain_text(sheet.get("name"), 31, empty=False)
        if INVALID_SHEET.search(title) or title.lower() in {value.lower() for value in workbook.sheetnames}:
            raise OfficeError("工作表名称无效或重复。", "INVALID_ARGUMENT")
        worksheet = workbook.create_sheet(title)
        rows = sheet.get("rows", [])
        if not isinstance(rows, list):
            raise OfficeError("工作表行必须为数组。", "INVALID_ARGUMENT")
        for row in rows:
            if not isinstance(row, list) or len(row) > 512:
                raise OfficeError("工作表行格式无效。", "INVALID_ARGUMENT")
            cells += len(row)
            if cells > MAX_CELLS:
                raise OfficeError("单元格数量超过处理上限。", "FILE_TOO_LARGE")
            worksheet.append([cell_value(value) for value in row])
        for style in object_list(sheet.get("styles", []), 512, allow_empty=True):
            set_cell(worksheet[checked_cell(style.get("cell"))], style)
    workbook.save(output)
    verify_xlsx(output, {})
    return {"verified": True, "sheets": workbook.sheetnames}, name


def read_xlsx(source: Path, args: dict) -> dict:
    xlsx_resource_budget(source)
    with open_xlsx(source, read_only=True, keep_links=False, data_only=args.get("data_only") is True) as workbook:
        sheet = args.get("sheet") or workbook.sheetnames[0]
        if not isinstance(sheet, str) or sheet not in workbook.sheetnames:
            raise OfficeError("工作表不存在。", "INVALID_ARGUMENT")
        worksheet = workbook[sheet]
        span = args.get("range")
        if span:
            col1, row1, col2, row2 = checked_range(span)
        else:
            col1, row1 = 1, 1
            col2 = min(worksheet.max_column or 20, 20)
            row2 = min(worksheet.max_row or 30, 30)
        if (col2 - col1 + 1) * (row2 - row1 + 1) > MAX_READ_CELLS:
            raise OfficeError("请缩小读取的单元格范围。", "FILE_TOO_LARGE")
        result = {"sheet": sheet, "sheets": workbook.sheetnames, "start_row": row1, "start_column": col1, "rows": []}
        budget = 40_000
        for row in worksheet.iter_rows(min_row=row1, max_row=row2, min_col=col1, max_col=col2, values_only=True):
            safe = []
            for value in row:
                if value is not None and not isinstance(value, (str, bool, int, float)):
                    value = str(value)
                if isinstance(value, str) and len(value) > 800:
                    value = value[:800] + "…"
                    result["truncated"] = True
                budget -= len(str(value))
                safe.append(value)
            if budget < 0:
                result["truncated"] = True
                break
            result["rows"].append(safe)
        return result


def edit_xlsx(source: Path, output: Path, args: dict) -> dict:
    source_cell_budget = xlsx_resource_budget(source)
    cells = object_list(args.get("cells", []), 1000, allow_empty=True)
    ranges = object_list(args.get("ranges", []), 1000, allow_empty=True)
    if not (cells or ranges):
        raise OfficeError("请提供要修改的单元格或区域。", "INVALID_ARGUMENT")
    requested_cells = len(cells)
    for change in ranges:
        col1, row1, col2, row2 = checked_range(change.get("range"))
        requested_cells += (col2 - col1 + 1) * (row2 - row1 + 1)
        if requested_cells > MAX_CELLS:
            raise OfficeError("修改的单元格数量超过处理上限。", "FILE_TOO_LARGE")
    if source_cell_budget + requested_cells > MAX_WORKBOOK_CELLS:
        raise OfficeError("源工作簿与本次修改合计超过浏览器处理上限。", "FILE_TOO_LARGE")
    with warnings.catch_warnings(record=True) as emitted, open_xlsx(source, keep_links=True, rich_text=True) as workbook:
        if any("not supported" in str(entry.message).lower() for entry in emitted):
            raise OfficeError("工作簿含有暂不能保留的 Excel 扩展。", "UNSUPPORTED_FORMAT")
        expected = {}

        def update(cell, change: dict) -> None:
            set_cell(cell, change)
            value = cell.value
            if isinstance(value, str) and not value:
                value = None
            elif type(value) in (float, int) and cell.is_date:
                value = from_excel(value, workbook.epoch, timedelta=is_timedelta_format(cell.number_format))
            expected[cell.parent.title, cell.coordinate] = (value, cell.number_format, bool(cell.font.b))

        def get_sheet(change: dict):
            sheet = change.get("sheet")
            if not isinstance(sheet, str) or sheet not in workbook.sheetnames:
                raise OfficeError("工作表不存在。", "INVALID_ARGUMENT")
            return workbook[sheet]

        for change in cells:
            update(get_sheet(change)[checked_cell(change.get("cell"))], change)
        changed_area = len(cells)
        for change in ranges:
            worksheet = get_sheet(change)
            col1, row1, col2, row2 = checked_range(change.get("range"))
            width, height = col2 - col1 + 1, row2 - row1 + 1
            changed_area += width * height
            if changed_area > MAX_CELLS:
                raise OfficeError("修改的单元格数量超过处理上限。", "FILE_TOO_LARGE")
            style = {key: change[key] for key in ("format", "bold") if key in change}
            values = change.get("values")
            if "values" in change:
                if not isinstance(values, list) or len(values) != height or any(
                    not isinstance(row, list) or len(row) != width for row in values
                ):
                    raise OfficeError("单元格数据的行列数必须和修改区域一致。", "INVALID_ARGUMENT")
            elif not style:
                raise OfficeError("请提供区域数据或格式。", "INVALID_ARGUMENT")
            for row in range(height):
                for column in range(width):
                    cell = worksheet.cell(row1 + row, col1 + column)
                    update(cell, style if values is None else {**style, "value": values[row][column]})
        workbook.save(output)
    del workbook
    verify_xlsx(output, expected)
    result = {"verified": True, "cells_changed": len(expected), "sheets": sorted({sheet for sheet, _ in expected})}
    if ranges:
        result["ranges_changed"] = len(ranges)
    return result
