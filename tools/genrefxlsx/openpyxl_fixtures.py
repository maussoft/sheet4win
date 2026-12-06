"""Writes the openpyxl test workbooks of internal/xlsx/testdata/openpyxl.

Every workbook <name>.xlsx comes with <name>.json, the cells, styles and
layout that openpyxl was asked to write, in the format of the
expectations of TestOpenpyxlFixtures. Run by tools/genrefxlsx when the
environment variable OPENPYXL_PYTHON names a Python with openpyxl:

    python -I openpyxl_fixtures.py <output directory>
"""

import datetime
import json
import os
import sys

from openpyxl import Workbook
from openpyxl.cell.rich_text import CellRichText, TextBlock
from openpyxl.cell.text import InlineFont
from openpyxl.styles import Alignment, Border, Font, PatternFill, Side
from openpyxl.styles.colors import Color
from openpyxl.workbook.defined_name import DefinedName

OUT = sys.argv[1]


def save(wb, name, expect):
    wb.save(os.path.join(OUT, name + ".xlsx"))
    with open(os.path.join(OUT, name + ".json"), "w", encoding="utf-8") as f:
        json.dump(expect, f, indent=1, sort_keys=True, ensure_ascii=False)
        f.write("\n")


def basic():
    wb = Workbook()
    ws = wb.active
    ws.title = "Basics"
    cells = {}
    ws["A1"] = 42
    cells["A1"] = {"t": "n", "v": 42}
    ws["A2"] = 3.25
    cells["A2"] = {"t": "n", "v": 3.25}
    ws["A3"] = -1e-7
    cells["A3"] = {"t": "n", "v": -1e-7}
    ws["B1"] = "text"
    cells["B1"] = {"t": "s", "v": "text"}
    ws["B2"] = "  spaced  "
    cells["B2"] = {"t": "s", "v": "  spaced  "}
    ws["B3"] = "multi\nline"
    cells["B3"] = {"t": "s", "v": "multi\nline"}
    ws["B4"] = "ünï €"
    cells["B4"] = {"t": "s", "v": "ünï €"}
    ws["C1"] = True
    cells["C1"] = {"t": "b", "v": True}
    ws["C2"] = False
    cells["C2"] = {"t": "b", "v": False}
    # openpyxl writes formulas without cached values.
    ws["D1"] = "=SUM(A1:A3)"
    cells["D1"] = {"t": "", "f": "SUM(A1:A3)"}
    ws["D2"] = '=IF(A1>1,"big","small")'
    cells["D2"] = {"t": "", "f": 'IF(A1>1,"big","small")'}
    ws["E1"] = datetime.datetime(2024, 3, 15, 12, 30)
    cells["E1"] = {"t": "n", "v": 45366.520833333336, "style": {"numFmt": "yyyy-mm-dd h:mm:ss"}}
    ws["E2"] = datetime.date(1900, 1, 1)
    cells["E2"] = {"t": "n", "v": 1, "style": {"numFmt": "yyyy-mm-dd"}}
    ws["E3"] = datetime.date(2000, 2, 29)
    cells["E3"] = {"t": "n", "v": 36585, "style": {"numFmt": "yyyy-mm-dd"}}
    ws["E4"] = datetime.time(18, 0)
    cells["E4"] = {"t": "n", "v": 0.75, "style": {"numFmt": "h:mm:ss"}}
    save(wb, "basic", {"sheets": [{"name": "Basics", "cells": cells}]})


def styles():
    wb = Workbook()
    ws = wb.active
    cells = {}

    def put(ref, value, style, **kw):
        c = ws[ref]
        c.value = value
        for k, v in kw.items():
            setattr(c, k, v)
        cells[ref] = {"t": "s" if isinstance(value, str) else "n", "v": value, "style": style}

    put("A1", "bold", {"bold": True}, font=Font(bold=True))
    put("A2", "italic", {"italic": True}, font=Font(italic=True))
    put("A3", "underline", {"underline": True}, font=Font(underline="single"))
    put("A4", "double underline", {"underline": True}, font=Font(underline="double"))
    put("A5", "strike", {"strike": True}, font=Font(strike=True))
    put("A6", "red arial 14", {"color": "FF0000", "font": "Arial", "size": 14},
        font=Font(name="Arial", size=14, color="FFFF0000"))
    put("A7", "fill", {"fill": "92D050"}, fill=PatternFill("solid", fgColor="92D050"))
    # openpyxl writes the Office 2007 theme: accent1 is 4F81BD, and 80%
    # lighter DCE6F2, as Excel shows them.
    put("A8", "theme color", {"color": "4F81BD"}, font=Font(color=Color(theme=4)))
    put("A9", "tinted theme", {"color": "DCE6F2"}, font=Font(color=Color(theme=4, tint=0.7999816888943144)))
    put("A10", "indexed", {"color": "FF0000"}, font=Font(color=Color(indexed=10)))
    thin = Side(style="thin")
    put("B1", "box", {"left": [1, ""], "right": [1, ""], "top": [1, ""], "bottom": [1, ""]},
        border=Border(left=thin, right=thin, top=thin, bottom=thin))
    put("B2", "thick red bottom", {"bottom": [5, "FF0000"]},
        border=Border(bottom=Side(style="thick", color="FFFF0000")))
    put("B3", "hair", {"bottom": [7, ""]}, border=Border(bottom=Side(style="hair")))
    put("C1", "center", {"hAlign": 2, "vAlign": 2}, alignment=Alignment(horizontal="center", vertical="center"))
    put("C2", "wrap", {"wrap": True}, alignment=Alignment(wrap_text=True))
    put("C3", "right indent", {"hAlign": 3, "indent": 3}, alignment=Alignment(horizontal="right", indent=3))
    put("C4", "top", {"vAlign": 1}, alignment=Alignment(vertical="top"))
    put("D1", 0.5, {"numFmt": "0%"}, number_format="0%")
    put("D2", 1234.5, {"numFmt": "#,##0.00"}, number_format="#,##0.00")
    put("D3", 1234.5, {"numFmt": '"$"#,##0.00_);[Red]\\("$"#,##0.00\\)'},
        number_format='"$"#,##0.00_);[Red]\\("$"#,##0.00\\)')
    put("D4", 45000, {"numFmt": "dd/mm/yyyy"}, number_format="dd/mm/yyyy")
    # openpyxl writes mm-dd-yy as the builtin format 14, which Excel
    # shows as m/d/yyyy in en-US.
    put("D5", 45000, {"numFmt": "m/d/yyyy"}, number_format="mm-dd-yy")
    save(wb, "styles", {"sheets": [{"name": "Sheet", "cells": cells}]})


def layout():
    wb = Workbook()
    ws = wb.active
    ws.title = "Layout"
    for r in range(1, 11):
        for c in range(1, 6):
            ws.cell(r, c, f"r{r}c{c}")
    ws.column_dimensions["A"].width = 20
    ws.column_dimensions["B"].width = 5.5
    ws.column_dimensions["D"].hidden = True
    ws.row_dimensions[2].height = 30
    ws.row_dimensions[4].hidden = True
    ws.merge_cells("A6:C7")
    ws.merge_cells("E1:E3")
    ws.freeze_panes = "B3"
    second = wb.create_sheet("Frozen rows")
    second["A1"] = "header"
    second.freeze_panes = "A2"
    wb.defined_names["Things"] = DefinedName("Things", attr_text="Layout!$A$1:$A$10")
    second.defined_names["Local"] = DefinedName("Local", attr_text="'Frozen rows'!$A$1")
    # Excel widths: points = trunc(((256*w + trunc(128/7))/256)*7) * 0.75
    save(wb, "layout", {
        "names": {"Things": "Layout!$A$1:$A$10", "Frozen rows!Local": "'Frozen rows'!$A$1"},
        "sheets": [
            {"name": "Layout", "cells": {"A1": {"t": "s", "v": "r1c1"}, "E10": {"t": "s", "v": "r10c5"}},
             "colWidths": {"A": 105, "B": 28.5}, "rowHeights": {"2": 30},
             "hiddenCols": ["D"], "hiddenRows": [4], "merges": ["A6:C7", "E1:E3"], "frozen": [2, 1]},
            {"name": "Frozen rows", "cells": {"A1": {"t": "s", "v": "header"}}, "frozen": [1, 0]},
        ]})


def rich_and_iso():
    wb = Workbook(iso_dates=True)
    ws = wb.active
    ws["A1"] = CellRichText("plain ", TextBlock(InlineFont(b=True), "bold"), " end")
    ws["A2"] = datetime.datetime(2024, 1, 15, 6, 0)
    ws["A3"] = datetime.date(1999, 12, 31)
    ws["A4"] = "_x0041_ stays"
    save(wb, "rich-iso", {"sheets": [{"name": "Sheet", "cells": {
        "A1": {"t": "s", "v": "plain bold end"},
        "A2": {"t": "n", "v": 45306.25},
        "A3": {"t": "n", "v": 36525},
        # openpyxl does not escape the underscore, so Excel (and Read)
        # decode _x0041_ as "A".
        "A4": {"t": "s", "v": "A stays"},
    }}]})


def write_only():
    # Streaming mode: no dimension computed in advance, rows appended.
    wb = Workbook(write_only=True)
    ws = wb.create_sheet("Stream")
    cells = {}
    for r in range(1, 501):
        ws.append([r, f"row {r}", r * 0.5, f"=A{r}*2"])
    for r in (1, 250, 500):
        cells[f"A{r}"] = {"t": "n", "v": r}
        cells[f"B{r}"] = {"t": "s", "v": f"row {r}"}
        cells[f"C{r}"] = {"t": "n", "v": r * 0.5}
        cells[f"D{r}"] = {"t": "", "f": f"A{r}*2"}
    save(wb, "write-only", {"sheets": [{"name": "Stream", "cells": cells}]})


basic()
styles()
layout()
rich_and_iso()
write_only()
