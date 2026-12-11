"""Pytest plugin running WeasyPrint's drawing tests (tests/draw) with
Poppler instead of Ghostscript, and with WeasyPrint-Go when WPGO_BIN is set.

From WeasyPrint's source tree (tests need its resources):

    PYTHONPATH=/path/to/tools/wpdrawtests pytest -p plugin tests/draw
    WPGO_BIN=/tmp/wpdraw PYTHONPATH=... pytest -p plugin tests/draw

WPGO_BIN is the wpdrawtests command of this folder. With WPGO_COMPARE=1,
the pixels expected by tests are replaced by WeasyPrint's own rendering: a
failure is then a difference between WeasyPrint and WeasyPrint-Go, whatever
the rasterizer's or the environment's quirks. Pages are rendered at
96 dpi without antialiasing, sampling pixel centers like Ghostscript.
"""

import io
import itertools
import os
import subprocess
import tempfile

import pytest
from PIL import Image

_counter = itertools.count()
_SCALE = 4


def _pdf_to_image(pdf_path):
    """Render all pages of a PDF, stacked vertically like the test suite."""
    with tempfile.TemporaryDirectory() as tmp:
        # Poppler fills the pixels that shapes touch; Ghostscript those
        # whose center they cover: render 4 times larger and keep the
        # pixel centers.
        subprocess.run(
            ('pdftoppm', '-r', str(96 * _SCALE), '-aa', 'no', '-aaVector', 'no',
             '-png', pdf_path, os.path.join(tmp, 'p')), check=True)
        names = sorted(os.listdir(tmp))
        images = []
        for n in names:
            big = Image.open(os.path.join(tmp, n)).convert('RGB')
            w, h = round(big.width / _SCALE), round(big.height / _SCALE)
            image = Image.new('RGB', (w, h))
            src, dst = big.load(), image.load()
            for y in range(h):
                for x in range(w):
                    dst[x, y] = src[min(big.width - 1, x * _SCALE + _SCALE // 2),
                                    min(big.height - 1, y * _SCALE + _SCALE // 2)]
            images.append(image)
    if len(images) == 1:
        return images[0]
    width = max(image.width for image in images)
    height = sum(image.height for image in images)
    output = Image.new('RGBA', (width, height))
    top = 0
    for image in images:
        output.paste(image, (int((width - image.width) / 2), top))
        top += image.height
    return output


def _poppler_write_png(document, target=None, resolution=96, antialiasing=1,
                       zoom=4/30, split_images=False):
    with tempfile.NamedTemporaryFile(suffix='.pdf', delete=False) as pdf:
        document.write_pdf(pdf)
    try:
        image = _pdf_to_image(pdf.name)
    finally:
        os.remove(pdf.name)
    png = io.BytesIO()
    image.save(png, format='png')
    data = png.getvalue()
    if split_images:
        return [data]
    if target is None:
        return data
    if hasattr(target, 'write'):
        target.write(data)
    else:
        with open(target, 'wb') as fd:
            fd.write(data)


def _go_html_to_pixels(html):
    from tests.testing_utils import resource_path
    binary = os.environ['WPGO_BIN']
    resources = resource_path('')
    source = resources / f'_wpgo_{os.getpid()}_{next(_counter)}.html'
    source.write_text(html, encoding='utf-8')
    with tempfile.NamedTemporaryFile(suffix='.pdf', delete=False) as pdf:
        pass
    try:
        subprocess.run(
            (binary, '-ua', str(resources / 'tests_ua.css'), str(source), pdf.name),
            check=True, timeout=60)
        image = _pdf_to_image(pdf.name)
    finally:
        source.unlink()
        os.remove(pdf.name)
    return image.width, image.height, list(image.getdata())


def _compare_assert_pixels(original_html_to_pixels):
    def assert_pixels(name, expected_pixels, html):
        from tests import draw
        wp_width, wp_height, wp_pixels = original_html_to_pixels(html)
        width, height, pixels = _go_html_to_pixels(html)
        assert (wp_width, wp_height) == (width, height), (
            f'size {width}×{height}, WeasyPrint {wp_width}×{wp_height}')
        wp_pixels = [tuple(p[:3]) for p in wp_pixels]
        pixels = [tuple(p[:3]) for p in pixels]
        differences = sum(a != b for a, b in zip(pixels, wp_pixels))
        if differences:
            draw.write_png(name, pixels, width, height)
            draw.write_png(f'{name}.weasyprint', wp_pixels, width, height)
        assert not differences, f'{differences} pixels differ from WeasyPrint'
    return assert_pixels


@pytest.fixture(autouse=True)
def _wpgo_patches(monkeypatch):
    from weasyprint.document import Document
    from weasyprint.logger import LOGGER
    monkeypatch.setattr(Document, 'write_png', _poppler_write_png)
    # Environment warnings are no test failures.
    warning = LOGGER.warning

    def filtered_warning(message, *args, **kwargs):
        if 'HarfBuzz-Subset' not in str(message):
            warning(message, *args, **kwargs)
    monkeypatch.setattr(LOGGER, 'warning', filtered_warning)
    if os.environ.get('WPGO_BIN'):
        from tests import draw
        original = draw.html_to_pixels
        monkeypatch.setattr(draw, 'html_to_pixels', _go_html_to_pixels)
        if os.environ.get('WPGO_COMPARE'):
            monkeypatch.setattr(
                draw, 'assert_pixels', _compare_assert_pixels(original))
