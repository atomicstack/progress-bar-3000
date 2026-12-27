package app

import (
	"math"
	"time"

	"progress-bar-3000/internal/config"
	"progress-bar-3000/internal/input"
	"progress-bar-3000/internal/render"
)

// animationEvents keeps only the newest event of each kind, bounding work and
// memory regardless of producer frequency. redraws never restart an effect.
type animationEvents struct {
	rippleAt       time.Time
	rippleOrigin   float64
	rippleStrength float64
}

func (m *Model) recordAnimationEvent(b *bar, evt input.Event, at time.Time, previousValue float64) {
	if evt.Kind == input.KindReset {
		b.animations = animationEvents{}
		return
	}
	if m.cfg.TintAnimation.Has(config.TintAnimationMilestoneRipple) && (evt.Kind == input.KindValue || evt.Kind == input.KindTick || evt.Kind == input.KindIncrement) {
		total := b.state.EffectiveTotal()
		before, after := clampPercent(previousValue, total), clampPercent(b.state.Value, total)
		if total > 0 && after > before {
			b.animations.rippleAt = at
			b.animations.rippleOrigin = after
			b.animations.rippleStrength = math.Min(1, 0.3+2*(after-before))
		}
	}

}

func (a animationEvents) apply(opts *render.Options, cfg config.Config, at time.Time) {
	if cfg.TintAnimation.Has(config.TintAnimationMilestoneRipple) && !a.rippleAt.IsZero() {
		age := at.Sub(a.rippleAt).Seconds()
		if age >= 0 && age < render.MilestoneRippleDuration {
			opts.RippleAge = age
			opts.RippleOrigin = a.rippleOrigin
			opts.RippleStrength = a.rippleStrength
		}
	}
}
