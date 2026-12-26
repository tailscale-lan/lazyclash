package layout

import "math"

// BrailleBit maps a non-negative dot coordinate to its bit within a 2×4 cell.
func BrailleBit(x, y int) uint8 {
	bits := [4][2]uint8{{1, 8}, {2, 16}, {4, 32}, {64, 128}}
	return bits[y%4][x%2]
}

// RasterLine visits both endpoints and each intervening dot of a one-dot-wide
// Bresenham line. The caller owns clipping and composition of overlapping series.
func RasterLine(x, y, endX, endY int, plot func(int, int)) {
	dx, dy := int(math.Abs(float64(endX-x))), -int(math.Abs(float64(endY-y)))
	sx, sy := -1, -1
	if x < endX {
		sx = 1
	}
	if y < endY {
		sy = 1
	}
	err := dx + dy
	for {
		plot(x, y)
		if x == endX && y == endY {
			return
		}
		twice := 2 * err
		if twice >= dy {
			err += dy
			x += sx
		}
		if twice <= dx {
			err += dx
			y += sy
		}
	}
}
