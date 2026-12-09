"""Render pages with WeasyPrint for wptrun, without starting Python for
each page.

Reads JSON requests from stdin, one per line:
{"url": ..., "media": ..., "stylesheet": ..., "output": ...}
and answers each with one JSON line: {"ok": true} or {"ok": false,
"error": ...}.
"""

import json
import logging
import sys

import weasyprint

logging.getLogger('weasyprint').setLevel(logging.CRITICAL)

for line in sys.stdin:
    request = json.loads(line)
    try:
        weasyprint.HTML(url=request['url'], media_type=request['media']).write_pdf(
            request['output'],
            stylesheets=[weasyprint.CSS(filename=request['stylesheet'])])
        answer = {'ok': True}
    except BaseException as exception:  # noqa: B036
        answer = {'ok': False, 'error': f'{type(exception).__name__}: {exception}'}
    sys.stdout.write(json.dumps(answer) + '\n')
    sys.stdout.flush()
