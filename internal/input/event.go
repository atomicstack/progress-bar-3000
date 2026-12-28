package input

import (
	"progress-bar-3000/internal/config"
	fmtx "progress-bar-3000/internal/format"
)

type Kind string

const (
	KindFormat       Kind = "format"
	KindDetailFormat Kind = "detail_format"
	KindResetFormat  Kind = "reset_format"
	KindAddBar       Kind = "add_bar"
	KindRemoveBar    Kind = "remove_bar"
	KindSortBars     Kind = "sort_bars"
	KindMoveBar      Kind = "move_bar"
	KindPinTop       Kind = "pin_top"
	KindPinBottom    Kind = "pin_bottom"
	KindUnpin        Kind = "unpin"
	KindTick         Kind = "tick"
	KindValue        Kind = "value"
	KindIncrement    Kind = "increment"
	KindSetTotal     Kind = "set_total"
	KindPhase        Kind = "phase"
	KindLabel        Kind = "label"
	KindMeta         Kind = "meta"
	KindReset        Kind = "reset"
	KindOnComplete   Kind = "on_complete"
	KindSetSubphases Kind = "set_subphases"
	KindSubphase     Kind = "subphase"
)

type Event struct {
	Bar        string
	BarIndex   *int
	SortBy     config.BarSort
	Templates  []fmtx.Template
	MoveTo     int
	Kind       Kind
	Amount     float64
	Value      float64
	Total      int
	PhaseIndex int
	PhaseName  string
	Label      string
	Meta       map[string]string
	Phases     []string
	Command    string
	// parent phase is optional: an empty name targets the current phase.
	ParentPhase    string
	SubphaseName   string
	SubphaseIndex  int
	Subphases      []string
	PhaseSubphases map[int][]string
}
