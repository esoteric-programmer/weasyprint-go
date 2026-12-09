package draw

import (
	"bytes"
	"math/rand"
	"testing"
)

// unpredict undoes PNG predictors.
func unpredict(data []byte, comps, width, height int) []byte {
	stride := comps * width
	out := make([]byte, stride*height)
	prev := make([]byte, stride)
	for y := 0; y < height; y++ {
		f := data[y*(stride+1)]
		in := data[y*(stride+1)+1 : (y+1)*(stride+1)]
		row := out[y*stride : (y+1)*stride]
		for i := range row {
			var a, c byte
			if i >= comps {
				a, c = row[i-comps], prev[i-comps]
			}
			b := prev[i]
			switch f {
			case 0:
				row[i] = in[i]
			case 1:
				row[i] = in[i] + a
			case 2:
				row[i] = in[i] + b
			case 3:
				row[i] = in[i] + byte((int(a)+int(b))/2)
			case 4:
				row[i] = in[i] + paeth(a, b, c)
			}
		}
		prev = row
	}
	return out
}

func TestPNGPredict(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	for _, comps := range []int{1, 3, 4} {
		w, h := 37, 23
		data := make([]byte, comps*w*h)
		for i := range data {
			// Smooth areas and noise, so that all filters get chosen.
			data[i] = byte(i/comps%w*3 + r.Intn(8)*(i/(comps*w)%3))
		}
		p := pngPredict(data, comps, w, h)
		used := map[byte]bool{}
		for y := 0; y < h; y++ {
			used[p[y*(comps*w+1)]] = true
		}
		if got := unpredict(p, comps, w, h); !bytes.Equal(got, data) {
			t.Errorf("%d components: round trip differs", comps)
		}
		if len(used) < 2 {
			t.Errorf("%d components: filters %v", comps, used)
		}
	}
}
