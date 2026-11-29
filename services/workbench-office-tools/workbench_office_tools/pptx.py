"""Structured PowerPoint operations shared by the browser and service."""

import base64
from hashlib import sha256
import io
from pathlib import Path

from PIL import Image
from pptx import Presentation
from pptx.oxml.ns import qn
from pptx.shapes.picture import Picture
from pptx.util import Inches

from .files import OfficeError, checked_zip, file_name, integer, object_list, plain_text


def verify_slide_image(handle, expected_format: str | None = None) -> None:
    try:
        with Image.open(handle, formats=["PNG", "JPEG"]) as image:
            if expected_format is not None and image.format != expected_format:
                raise OfficeError("替换图片的内容与扩展名不一致。", "INVALID_ARGUMENT")
            if image.width * image.height > 16_000_000:
                raise OfficeError("图片像素数超过上限。", "FILE_TOO_LARGE")
            image.verify()
    except (ValueError, OSError, Image.DecompressionBombError) as exc:
        raise OfficeError("仅支持有效的 PNG 或 JPEG 图片。", "INVALID_ARGUMENT") from exc
    handle.seek(0)


def slide_image(value: object) -> io.BytesIO:
    if not isinstance(value, str) or len(value) > 180_000:
        raise OfficeError("图片数据无效或过大。", "INVALID_ARGUMENT")
    try:
        handle = io.BytesIO(base64.b64decode(value, validate=True))
    except ValueError as exc:
        raise OfficeError("图片数据无效。", "INVALID_ARGUMENT") from exc
    verify_slide_image(handle)
    return handle


def presentation_layouts(presentation):
    return [layout for master in presentation.slide_masters for layout in master.slide_layouts]


def add_slide(presentation, spec: dict) -> None:
    layouts = presentation_layouts(presentation)
    layout = integer(spec.get("layout", min(1, len(layouts) - 1)), 0, len(layouts) - 1)
    slide = presentation.slides.add_slide(layouts[layout])
    title = plain_text(spec.get("title") or "")
    content = plain_text(spec.get("text") or "")
    if slide.shapes.title is not None:
        slide.shapes.title.text = title
    elif title:
        slide.shapes.add_textbox(Inches(.7), Inches(.5), Inches(9), Inches(.7)).text = title
    if content:
        placeholder = next((item for item in slide.placeholders if item != slide.shapes.title and item.has_text_frame), None)
        if placeholder is None:
            placeholder = slide.shapes.add_textbox(Inches(.7), Inches(1.5), Inches(9), Inches(4.7))
        placeholder.text = content
    if spec.get("image_base64"):
        slide.shapes.add_picture(slide_image(spec["image_base64"]), Inches(6.6), Inches(4.2), height=Inches(2))


def remove_slides(presentation, indices) -> None:
    for index in sorted(indices, reverse=True):
        slide_id = presentation.slides._sldIdLst[index]
        presentation.part.drop_rel(slide_id.rId)
        presentation.slides._sldIdLst.remove(slide_id)


def create_pptx(args: dict, output: Path, template: Path | None = None) -> tuple[dict, str]:
    name = file_name(args.get("name") or "演示稿.pptx", ".pptx")
    if template is not None:
        with checked_zip(template, ".pptx"):
            pass
    presentation = Presentation(template)
    keep = args.get("keep_template_slides", False)
    if type(keep) is not bool:
        raise OfficeError("是否保留模板原有页面需要设置为布尔值。", "INVALID_ARGUMENT")
    original_count = len(presentation.slides)
    for spec in object_list(args.get("slides"), 100):
        add_slide(presentation, spec)
    if not keep:
        remove_slides(presentation, range(original_count))
    count = len(presentation.slides)
    presentation.save(output)
    verify_pptx(output, count)
    result = {"verified": True, "slides": count}
    if template is not None:
        result["template_slides_kept"] = original_count if keep else 0
    return result, name


def presentation_text(slide):
    for shape in slide.shapes:
        if shape.has_text_frame:
            yield shape.text_frame
        if shape.has_table:
            for row in shape.table.rows:
                for cell in row.cells:
                    yield cell.text_frame


def read_pptx(source: Path, args: dict) -> dict:
    with checked_zip(source, ".pptx"):
        pass
    presentation = Presentation(source)
    offset = integer(args.get("offset", 0), 0, len(presentation.slides))
    budget = 24_000
    slides = []
    for index in range(offset, min(offset + 20, len(presentation.slides))):
        slide = presentation.slides[index]
        title_shape = slide.shapes.title
        title = title_shape.text[:1000] if title_shape is not None else ""
        paragraphs = []
        for frame in presentation_text(slide):
            text = frame.text[:2000]
            if text:
                paragraphs.append(text)
        text = "\n".join(paragraphs)[: min(budget, 12_000)]
        pictures = [
            {"shape": number, "name": shape.name[:160]} for number, shape in enumerate(slide.shapes, 1)
            if isinstance(shape, Picture)
        ][:100]
        budget -= len(title) + len(text) + sum(len(picture["name"]) + 40 for picture in pictures)
        slides.append({"number": index + 1, "title": title, "text": text, "pictures": pictures})
        if budget <= 0:
            break
    result = {
        "slides": slides, "total": len(presentation.slides),
        "layouts": [{"index": index, "name": layout.name[:160]} for index, layout in enumerate(presentation_layouts(presentation))],
    }
    if offset + len(slides) < len(presentation.slides):
        result["next_offset"] = offset + len(slides)
    return result


def verify_pptx(output: Path, count: int, images: dict | None = None) -> None:
    with checked_zip(output, ".pptx"):
        pass
    slides = Presentation(output).slides
    if len(slides) != count:
        raise OfficeError("保存后无法核对幻灯片数量。", "VERIFY_FAILED")
    for (slide_id, index), digest in (images or {}).items():
        slide = slides.get(slide_id)
        if slide is None or sha256(slide.shapes[index].image.blob).hexdigest() != digest:
            raise OfficeError("保存后无法核对替换的图片。", "VERIFY_FAILED")


def replace_slide_image(slide, edit: dict, attachments: dict[str, Path]) -> tuple[int, str]:
    index = integer(edit.get("shape"), 1, len(slide.shapes))
    shape = slide.shapes[index - 1]
    if not isinstance(shape, Picture) or shape._pic.blipFill.blip is None:
        raise OfficeError("指定的图形不是图片。", "INVALID_ARGUMENT")
    if "image_version_id" in edit:
        path = attachments.get(edit["image_version_id"])
        if path is None or "image_base64" in edit:
            raise OfficeError("替换图片版本无效。", "INVALID_ARGUMENT")
        with path.open("rb") as image:
            verify_slide_image(image, "PNG" if path.suffix == ".png" else "JPEG")
            image_part, relation = slide.part.get_or_add_image_part(image)
    else:
        with slide_image(edit.get("image_base64")) as image:
            image_part, relation = slide.part.get_or_add_image_part(image)
    # Retain the existing picture XML, including bounds, crop, rotation and shape ID.
    blip = shape._pic.blipFill.blip
    old_rels = {blip.rEmbed, blip.attrib.pop(qn("r:link"), None)}
    svg_blip = "{http://schemas.microsoft.com/office/drawing/2016/SVG/main}svgBlip"
    for alternate in blip.iter(svg_blip):
        old_rels.add(alternate.get(qn("r:embed")))
        alternate.getparent().remove(alternate)
    blip.rEmbed = relation
    references = set(slide._element.xpath("//@r:*"))
    for old in old_rels:
        if old and old not in references and old in slide.part.rels:
            slide.part.drop_rel(old)
    return index - 1, sha256(image_part.blob).hexdigest()


def edit_pptx(source: Path, output: Path, args: dict, attachments: dict[str, Path]) -> dict:
    with checked_zip(source, ".pptx"):
        pass
    from .word import replace_nodes

    presentation = Presentation(source)
    replacements = []
    specs = object_list(args.get("replacements", []), 100, allow_empty=True)
    added = object_list(args.get("add_slides", []), 100, allow_empty=True)
    images = object_list(args.get("replace_images", []), 32, allow_empty=True)
    remove = args.get("remove_slides", [])
    if not isinstance(remove, list) or len(remove) > 100:
        raise OfficeError("要删除的幻灯片编号无效。", "INVALID_ARGUMENT")
    if not (specs or added or images or remove):
        raise OfficeError("请提供幻灯片修改操作。", "INVALID_ARGUMENT")
    sizes = [16 * 1024 * 1024]
    for spec in specs:
        old = plain_text(spec.get("old_text"), 4000, empty=False)
        new = plain_text(spec.get("new_text"), 8000)
        first = integer(spec.get("slide", 1), 1, len(presentation.slides)) - 1
        last = first + 1 if "slide" in spec else len(presentation.slides)
        count = 0
        for index in range(first, last):
            for frame in presentation_text(presentation.slides[index]):
                for paragraph in frame.paragraphs:
                    nodes = [run._r.find("{http://schemas.openxmlformats.org/drawingml/2006/main}t") for run in paragraph.runs]
                    count += replace_nodes([node for node in nodes if node is not None], old, new, sizes)
        replacements.append(count)
    indices = {integer(value, 1, len(presentation.slides)) - 1 for value in remove}
    expected_images = {}
    for image in images:
        index = integer(image.get("slide"), 1, len(presentation.slides)) - 1
        if index in indices:
            raise OfficeError("无法替换将被删除的幻灯片中的图片。", "INVALID_ARGUMENT")
        slide = presentation.slides[index]
        shape, digest = replace_slide_image(slide, image, attachments)
        expected_images[slide.slide_id, shape] = digest
    for spec in added:
        add_slide(presentation, spec)
    remove_slides(presentation, indices)
    count = len(presentation.slides)
    if count == 0:
        raise OfficeError("幻灯片至少保留一页。", "INVALID_ARGUMENT")
    presentation.save(output)
    verify_pptx(output, count, expected_images)
    result = {"verified": True, "replacements": replacements, "slides": count, "images_replaced": len(images)}
    if specs and not all(replacements):
        result["unmatched"] = sum(count == 0 for count in replacements)
    return result
