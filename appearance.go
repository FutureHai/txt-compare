package main

import (
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

type appearance struct {
	panel, title, action, dividerColor, gutterBG, number, blank               gfx.Color
	inline, underline, match, otherMatch, matchEdge, track, thumb, hoverThumb gfx.Color
	marker, rowBG, activeBG                                                   [5]gfx.Color
}

func (m *model) colors(dark bool) {
	m.dark = dark
	t := ui.LightTheme()
	if dark {
		t = ui.DarkTheme()
	}
	pair := func(light, night int) gfx.Color {
		if dark {
			return rgb(night)
		}
		return rgb(light)
	}
	t.Background = pair(0xffffff, 0x1c1f26)
	t.Foreground = pair(0x252d39, 0xdce3ee)
	t.MutedForeground = pair(0x566477, 0xa6b3c6)
	t.Border = pair(0xdde3eb, 0x343d4d)
	t.Hover = pair(0xe7ecf4, 0x303a4b)
	t.Input = pair(0x8390a4, 0x718099)
	t.Primary = pair(0x2854b8, 0x89acff)
	t.Ring = t.Primary
	t.PrimaryForeground = t.Background
	t.Selection = pair(0xc7dcff, 0x294c78)
	t.SelectionForeground = pair(0x172c49, 0xf1f5ff)
	t.Muted = pair(0xf5f7fa, 0x181d26)
	t.Card, t.Popover = t.Background, t.Background
	t.CardForeground, t.PopoverForeground = t.Foreground, t.Foreground
	t.Metrics.ControlHeight, t.Metrics.RadiusControl, t.Metrics.RadiusSurface = 32, 7, 12
	t.Metrics.FontSizeS, t.Metrics.FontSizeM, t.Metrics.FontSizeL = 13, 14, 16
	t.Metrics.PadControlX, t.Metrics.PadSurface = 10, 20
	m.palette = t
	m.appearance = appearance{
		panel: pair(0xf4f6fa, 0x13161d),
		title: pair(0x1d2633, 0xeef2f8), action: pair(0x354153, 0xcdd6e4),
		dividerColor: pair(0xcbd3df, 0x465268), gutterBG: pair(0xf8f9fc, 0x1e222a),
		number: pair(0x606e80, 0x98a6bc), blank: pair(0xf0f2f6, 0x222936),
		inline: pair(0xffda8b, 0x694819), underline: pair(0xb77817, 0xd7a64f),
		otherMatch: pair(0xd8eff6, 0x224051), match: pair(0xbcecf5, 0x164b5a), matchEdge: pair(0x087a92, 0x57c8de),
		track: pair(0xedf0f5, 0x252c38), thumb: pair(0x77859a, 0x8492a8), hoverThumb: pair(0x586a84, 0xa7b5ca),
		marker:   [5]gfx.Color{t.MutedForeground, pair(0xad6400, 0xeab65b), pair(0x16805a, 0x57c99a), pair(0xc43952, 0xf08091), pair(0x7754bb, 0xb99af0)},
		rowBG:    [5]gfx.Color{t.Background, pair(0xfff7e9, 0x302a22), pair(0xf0faf5, 0x192d29), pair(0xfff3f5, 0x32232a), pair(0xf1ecfc, 0x302a42)},
		activeBG: [5]gfx.Color{pair(0xe8ecf2, 0x2b3443), pair(0xffe8bc, 0x443824), pair(0xd2efdf, 0x204438), pair(0xf9dce2, 0x4a2a36), pair(0xe6dcfa, 0x403454)},
	}
}
