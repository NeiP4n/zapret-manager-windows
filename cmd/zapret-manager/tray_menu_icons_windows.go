package main

import "unsafe"

// Stroke paths use the same 24-unit coordinates as the panel's SVG icons.
// GDI draws them at the menu's native resolution without bitmap scaling.
var trayMenuIconPaths = map[string][][]point{
	"admin-terminal": {{{3, 5}, {21, 5}, {21, 19}, {3, 19}, {3, 5}}, {{7, 9}, {10, 12}, {7, 15}}, {{12, 15}, {17, 15}}},
	"status":         {{{3, 12}, {7, 12}, {10, 5}, {14, 19}, {17, 12}, {21, 12}}},
	"open":           {{{3, 5}, {21, 5}, {21, 19}, {3, 19}, {3, 5}}, {{3, 9}, {21, 9}}, {{7, 7}, {8, 7}}},
	"zapret":         {{{12, 3}, {20, 6}, {19, 13}, {16, 17}, {12, 21}, {8, 17}, {5, 13}, {4, 6}, {12, 3}}, {{8, 12}, {11, 15}, {16, 9}}},
	"vpn":            {{{5, 11}, {19, 11}, {19, 20}, {5, 20}, {5, 11}}, {{8, 11}, {8, 7}, {10, 4}, {14, 4}, {16, 7}, {16, 11}}, {{12, 14}, {12, 17}}},
	"autostart":      {{{12, 3}, {18, 5}, {21, 11}, {19, 17}, {14, 21}, {8, 20}, {3, 15}, {3, 9}, {7, 4}, {12, 3}}, {{12, 7}, {12, 12}, {16, 15}}},
	"shutdown":       {{{12, 3}, {12, 12}}, {{7, 6}, {4, 9}, {3, 14}, {6, 19}, {12, 21}, {18, 19}, {21, 14}, {20, 9}, {17, 6}}},
}

var procPolyline = gdi32.NewProc("Polyline")

func drawTrayMenuIcon(hdc uintptr, id string, x, y int32, color uintptr) {
	paths := trayMenuIconPaths[id]
	if len(paths) == 0 {
		return
	}
	pen, _, _ := procCreatePen.Call(psSolid, 2, color)
	if pen == 0 {
		return
	}
	old, _, _ := procSelectObject.Call(hdc, pen)
	defer procDeleteObject.Call(pen)
	defer procSelectObject.Call(hdc, old)
	for _, path := range paths {
		points := make([]point, len(path))
		for i, p := range path {
			points[i] = point{x + p.X*18/24, y + p.Y*18/24}
		}
		if len(points) > 1 {
			procPolyline.Call(hdc, uintptr(unsafe.Pointer(&points[0])), uintptr(len(points)))
		}
	}
}
