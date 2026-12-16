# ICO generation

The three PNG masters were extracted without re-encoding from the original
256px ICO frames (classic, blue, graphite). They retain the existing Z art.
The previous generator was referenced as hidden_files/icon-build/make_icons.py,
but that path is not tracked in the repository.

Use Python 3 and Pillow (validated with Pillow 12.2.0):

    python3 tools/icon-build/make_icons.py
    python3 tools/icon-build/make_icons.py --check

The generator uses premultiplied-alpha resizing, exports straight BGRA for
small 32-bit DIB entries, creates a DWORD-aligned AND mask from alpha=0,
and retains PNG entries above 48 px. All images have a clear outer border.
The byte check is verified with the same Pillow/zlib environment; different
encoder versions may generate different PNG byte streams. No Windows execution
or font installation is required.

Windows acceptance remains separate: check the real notification area on
dark/light taskbars at 100%, 125%, 150%, 175%, 200%, 250% and 300%; change
DPI and restart Explorer, switch all three color variants, and check mixed-DPI
monitors. The loader targets the primary Shell_TrayWnd metric; Windows may
render additional notification surfaces differently.
