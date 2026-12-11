package css

// FilterFunc is a function of the filter property. Amount is the argument
// of the color functions (radians for hue-rotate), Blur the standard
// deviation of blur(), and Shadow the argument of drop-shadow().
type FilterFunc struct {
	Name   string
	Amount float64
	Blur   Length
	Shadow Shadow
}

// parseFilter parses a list of filter functions (CSS Filter Effects 1).
// References to SVG filters (url()) are not supported.
func parseFilter(ts []Token, ctx *ParseCtx) Value {
	if t, ok := single(ts); ok && t.IsIdent("none") {
		return Keyword("none")
	}
	var out []FilterFunc
	for _, t := range ts {
		if t.Type != TFunction {
			return nil
		}
		args := RemoveWS(t.Children)
		f := FilterFunc{Name: t.Value, Blur: Px(0)}
		switch t.Value {
		case "brightness", "contrast", "grayscale", "invert", "opacity", "saturate", "sepia":
			f.Amount = 1
			if len(args) > 1 {
				return nil
			}
			if len(args) == 1 {
				switch args[0].Type {
				case TNumber:
					f.Amount = args[0].Num
				case TPercentage:
					f.Amount = args[0].Num / 100
				default:
					return nil
				}
			}
			if f.Amount < 0 {
				return nil
			}
			switch t.Value {
			case "grayscale", "invert", "opacity", "sepia":
				f.Amount = min(f.Amount, 1)
			}
		case "hue-rotate":
			if len(args) > 1 {
				return nil
			}
			if len(args) == 1 {
				a, ok := angleToRad(args[0])
				if !ok {
					return nil
				}
				f.Amount = a
			}
		case "blur":
			if len(args) > 1 {
				return nil
			}
			if len(args) == 1 {
				l, ok := parseLengthToken(args[0], false, false)
				if !ok {
					return nil
				}
				f.Blur = l
			}
		case "drop-shadow":
			// A single shadow without inset and spread.
			lengths := 0
			for _, a := range args {
				if a.IsIdent("inset") || a.IsIdent("none") {
					return nil
				}
				if _, ok := parseLengthToken(a, true, false); ok {
					lengths++
					if _, ok := parseLengthToken(a, false, false); lengths == 3 && !ok {
						return nil // negative blur radius
					}
				}
			}
			sh, ok := parseShadows(args, ctx).([]Shadow)
			if !ok || len(sh) != 1 || lengths > 3 {
				return nil
			}
			f.Shadow = sh[0]
		default:
			return nil
		}
		out = append(out, f)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// expandMask expands the mask shorthand: layers like those of background,
// with a mask mode and without color and attachment. Layers are always
// composited with "add", and the shorthand resets mask-border.
func expandMask(ts []Token, ctx *ParseCtx) ([]PropValue, bool) {
	var (
		images         []Value
		repeats        []Repeat
		positions      []Position
		sizes          []BgSize
		clips, origins []string
		modes          []string
	)
	for _, layer := range SplitOnComma(ts) {
		var rest []Token
		mode, hasBox, noClip := "", false, false
		for _, t := range RemoveWS(layer) {
			if t.Type == TIdent {
				switch t.Value {
				case "alpha", "luminance", "match-source":
					if mode != "" {
						return nil, false
					}
					mode = t.Value
					continue
				case "add":
					continue
				case "no-clip":
					noClip = true
					continue
				case "border-box", "padding-box", "content-box":
					hasBox = true
				case "scroll", "fixed", "local":
					return nil, false
				}
			}
			rest = append(rest, t)
		}
		if mode == "" {
			mode = "match-source"
		}
		if len(rest) == 0 {
			return nil, false
		}
		pvs, ok := expandBackground(rest, ctx)
		if !ok {
			return nil, false
		}
		for _, pv := range pvs {
			switch pv.ID {
			case PBackgroundColor:
				if pv.Value != CSSWide("initial") {
					return nil, false
				}
			case PBackgroundImage:
				images = append(images, pv.Value.([]Value)...)
			case PBackgroundRepeat:
				repeats = append(repeats, pv.Value.([]Repeat)...)
			case PBackgroundPosition:
				positions = append(positions, pv.Value.([]Position)...)
			case PBackgroundSize:
				sizes = append(sizes, pv.Value.([]BgSize)...)
			case PBackgroundClip:
				if noClip {
					clips = append(clips, "no-clip")
				} else {
					clips = append(clips, pv.Value.([]string)...)
				}
			case PBackgroundOrigin:
				if hasBox {
					origins = append(origins, pv.Value.([]string)...)
				} else {
					origins = append(origins, "border-box")
				}
			}
		}
		modes = append(modes, mode)
	}
	out := []PropValue{
		{PMaskImage, images}, {PMaskRepeat, repeats}, {PMaskPosition, positions}, {PMaskSize, sizes},
		{PMaskClip, clips}, {PMaskOrigin, origins}, {PMaskMode, modes},
	}
	for _, id := range []PropID{PMaskBorderSource, PMaskBorderSlice, PMaskBorderWidth, PMaskBorderOutset, PMaskBorderRepeat, PMaskBorderMode} {
		out = append(out, PropValue{id, CSSWide("initial")})
	}
	return out, true
}
