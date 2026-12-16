#!/usr/bin/env python3
"""Regenerate the original Z artwork as alpha-correct multiresolution ICOs.

Requires Pillow; the source PNGs are the original 256px resource frames.
No network access or font dependency. --check compares bytes without writing.
"""
import argparse
import io
from pathlib import Path
import struct
from PIL import Image

ROOT = Path(__file__).resolve().parents[2]
SIZES = (16,20,24,28,32,36,40,44,48,56,64,72,80,96,128,256)
TARGETS = {
    "classic": ("cmd/zapret-manager/app.ico", "cmd/zapret-manager/tray.ico"),
    "blue": ("internal/app/icons/blue.ico",),
    "graphite": ("internal/app/icons/graphite.ico",),
}

def raster(master, size):
    # Work in premultiplied alpha while filtering to avoid an RGB matte
    # at rounded edges. A small clear border avoids clipping when the
    # shell composites or scales the icon.
    inset = max(1, round(size / 64))
    scaled = master.convert("RGBa").resize(
        (size-2*inset, size-2*inset), Image.Resampling.LANCZOS
    ).convert("RGBA")
    canvas = Image.new("RGBA", (size,size))
    canvas.paste(scaled, (inset,inset))
    # Windows DIB alpha is straight, not premultiplied; clear invisible RGB.
    canvas.putdata([(r,g,b,a) if a else (0,0,0,0) for r,g,b,a in canvas.getdata()])
    return canvas

TRAY_COLORS = {"classic": (195, 76, 8), "blue": (23, 91, 207), "graphite": (66, 75, 92)}

def small_icon(name, size):
    # Draw the mark on the target pixel grid. The original 256px art has
    # fine highlights that merge into white fringes at tray sizes.
    scale = 8
    n = size * scale
    im = Image.new("RGBA", (n, n))
    from PIL import ImageDraw
    d = ImageDraw.Draw(im)
    margin = max(1, round(size * .065))
    radius = round(size * .20 * scale)
    d.rounded_rectangle((margin*scale, margin*scale,
                         (size-margin)*scale-1, (size-margin)*scale-1),
                        radius=radius, fill=TRAY_COLORS[name]+(255,))
    left = round(size*.25)
    right = size-left
    top = round(size*.25)
    bottom = size-top
    bar = max(2, round(size*.125))
    slant = max(bar+1, round(size*.27))
    points = [(left,top),(right,top),(right,top+bar),
              (left+slant,bottom-bar),(right,bottom-bar),
              (right,bottom),(left,bottom),(left,bottom-bar),
              (right-slant,top+bar),(left,top+bar)]
    d.polygon([(x*scale,y*scale) for x,y in points], fill=(255,255,255,255))
    return im.convert("RGBa").resize((size,size), Image.Resampling.BOX).convert("RGBA")

def dib(im):
    w,h = im.size
    stride = ((w+31)//32)*4
    xor = bytearray()
    mask = bytearray(stride*h)
    for row,y in enumerate(range(h-1,-1,-1)):
        for x in range(w):
            r,g,b,a = im.getpixel((x,y))
            xor.extend((b,g,r,a))
            if a == 0:
                mask[row*stride+x//8] |= 0x80 >> (x%8)
    return struct.pack("<IiiHHIIiiII",40,w,h*2,1,32,0,len(xor)+len(mask),0,0,0,0)+xor+mask

def ico(master, name):
    entries = []
    for size in SIZES:
        im = small_icon(name,size) if size <= 48 else raster(master,size)
        if size <= 48:
            payload = dib(im)
        else:
            buf = io.BytesIO()
            im.save(buf,format="PNG",compress_level=9)
            payload = buf.getvalue()
        entries.append((size,payload))
    offset = 6+16*len(entries)
    directory = bytearray(struct.pack("<HHH",0,1,len(entries)))
    for size,payload in entries:
        dim = size % 256
        directory.extend(struct.pack("<BBBBHHII",dim,dim,0,0,1,32,len(payload),offset))
        offset += len(payload)
    return bytes(directory)+b"".join(payload for _,payload in entries)

def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--check",action="store_true")
    args = parser.parse_args()
    for name,targets in TARGETS.items():
        with Image.open(Path(__file__).with_name(name+".png")) as master:
            data = ico(master.convert("RGBA"), name)
        for target in targets:
            path = ROOT/target
            if args.check:
                if path.read_bytes()!=data:
                    raise SystemExit("Resource differs: "+target)
            else:
                path.write_bytes(data)
            print(("verified " if args.check else "generated ")+target)

if __name__=="__main__":
    main()
