// Package styles holds the per-session Theme and the layout arithmetic every screen shares.
package styles

import (
	"image/color"

	lg "charm.land/lipgloss/v2"
)

const (
	BlockGap  = 1
	ColumnGap = 4
)

type Theme struct {
	Dark bool

	Text      color.Color
	TextMuted color.Color
	TextDim   color.Color

	Accent    color.Color
	Heading   color.Color
	AccentAlt color.Color

	Error   color.Color
	Success color.Color
	Warning color.Color

	Selection color.Color

	Border      color.Color
	BorderMuted color.Color

	CardFace color.Color
	CardBack color.Color
	SuitRed  color.Color
	SuitDark color.Color

	UnoRed    color.Color
	UnoYellow color.Color
	UnoGreen  color.Color
	UnoBlue   color.Color
	UnoInk    color.Color

	TurnFg color.Color
	TurnBg color.Color

	Chips      [4]color.Color
	Placements [3]color.Color

	Box                lg.Style
	Title              lg.Style
	Welcome            lg.Style
	SectionHeading     lg.Style
	ActionsText        lg.Style
	LobbyCode          lg.Style
	HostTag            lg.Style
	GuestTag           lg.Style
	PlayerItemSelected lg.Style
	ErrorText          lg.Style
	SuccessText        lg.Style
	WarningText        lg.Style
	Muted              lg.Style
	Dim                lg.Style
	Accented           lg.Style
	TurnName           lg.Style
	HintKey            lg.Style

	CardFrame  lg.Style
	PickerBox  lg.Style
	PickerCell lg.Style
	MeldBox    lg.Style
}

var fallbackTheme = NewTheme(true)

func Or(t *Theme) *Theme {
	if t == nil {
		return fallbackTheme
	}
	return t
}

func NewTheme(isDark bool) *Theme {
	t := &Theme{Dark: isDark}
	pick := lg.LightDark(isDark)
	t.setInterfaceColors(pick)
	t.setTableColors(pick)
	t.setTextStyles()
	t.setFrameStyles()
	return t
}

func (t *Theme) setInterfaceColors(pick lg.LightDarkFunc) {
	t.Text = pick(lg.Color("#1A1A1A"), lg.Color("#FAFAFA"))
	t.TextMuted = pick(lg.Color("#4A4A4A"), lg.Color("#D4D4D4"))
	t.TextDim = pick(lg.Color("#5F5F5F"), lg.Color("#B4B4B4"))

	t.Accent = pick(lg.Color("#7A6100"), lg.Color("#FFD700"))
	t.Heading = pick(lg.Color("#8A5200"), lg.Color("#FFB454"))
	t.AccentAlt = pick(lg.Color("#0A6E6E"), lg.Color("#6BE3E3"))

	t.Error = pick(lg.Color("#B00020"), lg.Color("#FF9494"))
	t.Success = pick(lg.Color("#0F7A3D"), lg.Color("#6FD48A"))
	t.Warning = pick(lg.Color("#8A5200"), lg.Color("#FFB454"))

	t.Selection = pick(lg.Color("#7A6100"), lg.Color("#FFD700"))

	t.Border = pick(lg.Color("#5F5F5F"), lg.Color("#949494"))
	t.BorderMuted = pick(lg.Color("#808080"), lg.Color("#9A9A9A"))
}

func (t *Theme) setTableColors(pick lg.LightDarkFunc) {
	t.CardFace = pick(lg.Color("#2A2A2A"), lg.Color("#EEEEEE"))
	t.CardBack = pick(lg.Color("#6A6A6A"), lg.Color("#8A8A8A"))
	t.SuitRed = pick(lg.Color("#C0261F"), lg.Color("#FF9494"))
	t.SuitDark = pick(lg.Color("#1A1A1A"), lg.Color("#DDDDDD"))

	t.UnoRed = pick(lg.Color("#C0261F"), lg.Color("#FF9494"))
	t.UnoYellow = pick(lg.Color("#7A6100"), lg.Color("#FFD700"))
	t.UnoGreen = pick(lg.Color("#0F7A3D"), lg.Color("#6FD48A"))
	t.UnoBlue = pick(lg.Color("#1F4FA8"), lg.Color("#A8C5FF"))
	t.UnoInk = pick(lg.Color("#FFFFFF"), lg.Color("#1A1A1A"))

	t.TurnFg = pick(lg.Color("#FFFFFF"), lg.Color("#1A1A1A"))
	t.TurnBg = pick(lg.Color("#6B4F1D"), lg.Color("#E8D5A3"))

	t.Chips = [4]color.Color{
		pick(lg.Color("#2A2A2A"), lg.Color("#EDEDED")),
		pick(lg.Color("#1F4FA8"), lg.Color("#7FA8F5")),
		pick(lg.Color("#1E6B34"), lg.Color("#6FBF73")),
		pick(lg.Color("#A32020"), lg.Color("#E88A8A")),
	}
	t.Placements = [3]color.Color{
		pick(lg.Color("#7A6100"), lg.Color("#FFD700")),
		pick(lg.Color("#5A5A5A"), lg.Color("#C8C8C8")),
		pick(lg.Color("#8A4B14"), lg.Color("#E6B37A")),
	}
}

func (t *Theme) setTextStyles() {
	t.Title = lg.NewStyle().Bold(true).Foreground(t.Text)
	t.Welcome = lg.NewStyle().Bold(true).Foreground(t.AccentAlt)
	t.SectionHeading = lg.NewStyle().Bold(true).Foreground(t.Heading)
	t.ActionsText = lg.NewStyle().Foreground(t.TextMuted)
	t.LobbyCode = lg.NewStyle().Bold(true).Foreground(t.Heading)
	t.HostTag = lg.NewStyle().Bold(true).Foreground(t.Accent)
	t.GuestTag = lg.NewStyle().Foreground(t.TextMuted)
	t.PlayerItemSelected = lg.NewStyle().Foreground(t.Selection)
	t.ErrorText = lg.NewStyle().Foreground(t.Error)
	t.SuccessText = lg.NewStyle().Foreground(t.Success)
	t.WarningText = lg.NewStyle().Foreground(t.Warning)
	t.Muted = lg.NewStyle().Foreground(t.TextMuted)
	t.Dim = lg.NewStyle().Foreground(t.TextDim)
	t.Accented = lg.NewStyle().Bold(true).Foreground(t.Accent)
	t.HintKey = lg.NewStyle().Bold(true).Foreground(t.Text)
	t.TurnName = lg.NewStyle().Bold(true).Foreground(t.TurnFg).Background(t.TurnBg).Padding(0, 1)
}

func (t *Theme) setFrameStyles() {
	rounded := lg.NewStyle().Border(lg.RoundedBorder())
	t.Box = rounded.BorderForeground(t.Border).Padding(1, 2)
	t.CardFrame = rounded.BorderForeground(t.CardFace)
	t.PickerBox = rounded.BorderForeground(t.Selection).Padding(1, 2)
	t.PickerCell = rounded.Padding(0, 1)
	t.MeldBox = rounded.BorderForeground(t.BorderMuted).Padding(0, 1)
}
