package myuri

import (
	"context"
	"math"
)

// Scroll planning (scroll-plan.ts, actions.ts). Settings.Scroll.FinishPosition
// is where the planner puts the target: 0 top, 0.5 middle, 1 bottom of the
// clear band. The page-side reads are the Target's: myuri runs SCROLL_PLAN_JS and HIT_TEST_JS in the page, and
// FRAME_VIEW_JS on a frame's element, and so must whoever implements Target and Frame.

const (
	// scrollPad is the top and bottom margin (px) of the band the target is scrolled into.
	scrollPad = 20 // max(20, viewportPadding+5)
	// scrollEdge is the left and right margin (px) of the region the cursor may land in.
	scrollEdge = viewportPadding
	// scrollPasses are the scroll plans played before an element is taken as in view
	// (one that moves as it scrolls needs more than one).
	scrollPasses = 3
	// Until the wheel is calibrated, a scroll into view of more than wheelProbeMinPx
	// page px turns only wheelProbeShare of it first and measures how far the page
	// moved, so the rest lands where it should: a browser whose notch moves the page
	// 132 px rather than 100 would otherwise overshoot by a third.
	wheelProbeMinPx, wheelProbeShare = 400, 0.5
	// landingEvery and landingLimit: how often a wheel's scroll is checked for
	// having landed, and how long it may take, in ms.
	landingEvery, landingLimit = 50, 1000
)

// PlanArgs are the arguments of SCROLL_PLAN_JS, in the window the plan runs in:
// FromX and FromY are the cursor, Page the page's viewport.
type PlanArgs struct {
	FinishPosition float64 `json:"finishPosition"`
	Pad            float64 `json:"pad"`
	Edge           float64 `json:"edge"`
	FromX          float64 `json:"fromX"`
	FromY          float64 `json:"fromY"`
	Page           Box     `json:"page"`
	Clip           *Box    `json:"clip,omitempty"`  // what shows of a frame's window
	Still          bool    `json:"still,omitempty"` // the frame says no wheel scrolls its window
	Part           *Box    `json:"part,omitempty"`  // the part to scroll to, in a plan for a frame element
}

// ScrollPlan is what SCROLL_PLAN_JS returns, in the window it ran in.
type ScrollPlan struct {
	InView  bool       `json:"inView"`
	DeltaY  float64    `json:"deltaY"`
	HoverX  float64    `json:"hoverX"`
	HoverY  float64    `json:"hoverY"`
	IsPage  bool       `json:"isPage"`
	Room    *float64   `json:"room"`    // how far the chosen scroller can still go; nil when not said
	Region  *Box       `json:"region"`  // where a press may land; nil if the target is outside the viewport or covered
	Box     Box        `json:"box"`     // the target's border box
	Borders [2]float64 `json:"borders"` // left and top border widths

	// cutOff is set by measure: the frames leave no part to press and no wheel brings one into view.
	cutOff bool
}

// Element is an element the page functions run on, each in the element's own window.
type Element interface {
	// Plan runs SCROLL_PLAN_JS on the element; nil when it is not visible.
	Plan(ctx context.Context, args PlanArgs) (*ScrollPlan, error)
	// HitTest runs HIT_TEST_JS at (x, y): why a press there would miss the element, or "" when it lands.
	HitTest(ctx context.Context, x, y float64, pressing bool) (string, error)
}

// Target is an element on the page, read in the page. Coordinates are in the
// viewport of the window that holds the element; Offset is that window's origin
// in the top page, whose viewport mouse input is dispatched in.
type Target interface {
	Element
	// Offset is the element's frame origin in the top page; ok is false when the element is not found.
	Offset(ctx context.Context) (dx, dy float64, ok bool, err error)
	// Frames are the frame elements around the target's window, innermost first; none in the page's own window.
	Frames(ctx context.Context) ([]Frame, error)
}

// Frame is a frame element around a Target.
type Frame interface {
	Element
	// View runs FRAME_VIEW_JS on the frame element. shown is the part of the
	// window it is in that shows, nil for all of it.
	View(ctx context.Context, shown *Box) (FrameView, error)
}

// FrameView is what FRAME_VIEW_JS returns, in the window that holds the frame element.
type FrameView struct {
	Box     Box  `json:"box"`     // the frame's viewport
	Clip    Box  `json:"clip"`    // what shows of it
	Scrolls bool `json:"scrolls"` // whether a wheel may scroll the frame's window
}

// usablePx is the least width and height (px) of a part to press.
const usablePx = 6

const cutOffReason = "element is outside the visible part of its frame and no wheel can scroll it into view " +
	"(a humanized action only does what real input can; Playwright scrolls from script with humanize off)"

func (b Box) shifted(dx, dy float64) Box { return Box{b.X + dx, b.Y + dy, b.Width, b.Height} }

// common is what two boxes share; a width or height of 0 or less when they share nothing.
func (b Box) common(o Box) Box {
	x, y := math.Max(b.X, o.X), math.Max(b.Y, o.Y)
	return Box{x, y, math.Min(b.X+b.Width, o.X+o.Width) - x, math.Min(b.Y+b.Height, o.Y+o.Height) - y}
}

func (b Box) usable() bool { return b.Width >= usablePx && b.Height >= usablePx }

// outerFrame is a frame around a target in page px: (x, y) is the origin of the
// window holding the frame element, and the view is of the frame's own window.
type outerFrame struct {
	Frame
	FrameView
	x, y float64
}

// around is the frames around target, outermost first. page, when not nil, is
// the page's viewport, which each Clip is then also cut to.
func (a *Actions) around(ctx context.Context, target Target, page *Box) ([]outerFrame, error) {
	frames, err := target.Frames(ctx)
	if err != nil {
		return nil, err
	}
	var out []outerFrame
	x, y, shown := 0.0, 0.0, page
	for i := len(frames) - 1; i >= 0; i-- {
		var here *Box
		if shown != nil {
			b := shown.shifted(-x, -y)
			here = &b
		}
		view, err := frames[i].View(ctx, here)
		if err != nil {
			return nil, err
		}
		view.Box, view.Clip = view.Box.shifted(x, y), view.Clip.shifted(x, y)
		out = append(out, outerFrame{frames[i], view, x, y})
		clip := view.Clip
		x, y, shown = view.Box.X, view.Box.Y, &clip
	}
	return out, nil
}

// measure is the scroll plan of target in top-page px, or nil when it is not
// visible. When nothing in the target's own window brings it into view, the
// scroll is that of the nearest window around it that does.
func (a *Actions) measure(ctx context.Context, target Target) (*ScrollPlan, error) {
	dx, dy, ok, err := target.Offset(ctx)
	if err != nil || !ok {
		return nil, err
	}
	here, err := a.here(ctx)
	if err != nil {
		return nil, err
	}
	w, h, err := a.host.Viewport(ctx)
	if err != nil {
		return nil, err
	}
	page := Box{0, 0, w, h}
	around, err := a.around(ctx, target, &page)
	if err != nil {
		return nil, err
	}
	// args are a plan's in the window at (x, y) on the page, which is that of around[of] (the page's own for -1).
	args := func(x, y float64, of int, part *Box) PlanArgs {
		arg := PlanArgs{
			FinishPosition: a.settings.Scroll.FinishPosition, Pad: scrollPad, Edge: scrollEdge,
			FromX: here.X - x, FromY: here.Y - y, Page: page.shifted(-x, -y),
		}
		if of >= 0 {
			clip := around[of].Clip.shifted(-x, -y)
			arg.Clip, arg.Still = &clip, !around[of].Scrolls
		}
		if part != nil {
			p := part.shifted(-x, -y)
			arg.Part = &p
		}
		return arg
	}
	last := len(around) - 1
	plan, err := target.Plan(ctx, args(dx, dy, last, nil))
	if err != nil || plan == nil {
		return nil, err
	}
	plan.HoverX += dx
	plan.HoverY += dy
	plan.Box = plan.Box.shifted(dx, dy)
	if plan.Region != nil {
		r := plan.Region.shifted(dx, dy)
		plan.Region = &r
	}
	if last < 0 {
		return plan, nil
	}
	shown := plan.Box.common(around[last].Clip)
	// A wheel moves the target up or down, so the columns the frames show stay
	// as they are: a target outside of them is not scrolled for, in any window.
	narrow := !plan.InView && shown.Width < usablePx
	if !narrow && (plan.InView || math.Abs(plan.DeltaY) >= 1) {
		return plan, nil
	}
	// Each window around the target, for the part of the target the frames
	// inside it show at all: what a frame cuts off, only its own scroll shows.
	part := plan.Box
	for i := last; i >= 0; i-- {
		f := around[i]
		part = part.common(f.Box)
		if !(part.Width > 0 && part.Height > 0) {
			break
		}
		if narrow {
			continue
		}
		outer, err := f.Plan(ctx, args(f.x, f.y, i-1, &part))
		if err != nil {
			return nil, err
		}
		if outer != nil && !outer.InView && math.Abs(outer.DeltaY) >= 1 {
			plan.DeltaY, plan.HoverX, plan.HoverY = outer.DeltaY, outer.HoverX+f.x, outer.HoverY+f.y
			plan.IsPage, plan.Room = outer.IsPage, outer.Room
			return plan, nil
		}
	}
	if narrow {
		plan.DeltaY = 0
	}
	// Cut off: a frame's window leaves no part of the target to press, or what
	// is around a frame clips it where the page itself would show it.
	plan.cutOff = !part.usable() || (!shown.usable() && plan.Box.common(page).usable())
	return plan, nil
}

// IntoView scrolls target into view with the wheel, or as Options.IntoView does.
func (a *Actions) IntoView(ctx context.Context, target Target) error {
	if a.intoView != nil {
		return a.intoView(ctx, target)
	}
	probed := false
	for i := 0; i < scrollPasses; {
		plan, err := a.measure(ctx, target)
		if err != nil {
			return err
		}
		if plan == nil || plan.InView || math.Abs(plan.DeltaY) < 1 {
			return nil
		}
		// Over the scroller the plan chose, so the wheel scrolls it.
		if err := a.Move(ctx, plan.HoverX, plan.HoverY); err != nil {
			return err
		}
		probe := !probed && a.wheelScale == 0 && math.Abs(plan.DeltaY) > wheelProbeMinPx
		probed = probed || probe
		delta := plan.DeltaY
		if probe {
			delta *= wheelProbeShare
		}
		a.wheelSent = math.NaN()
		if err := a.Wheel(ctx, 0, delta); err != nil {
			return err
		}
		if err := a.landed(ctx, target); err != nil {
			return err
		}
		// The target moves up the page as the page scrolls down. A scroller
		// that ran out (no move left in the plan) may have cut the scroll short.
		// Read after every scroll: a browser that stalls mid-scroll looks landed
		// with part of the scroll still to come, and a scale read then is too high.
		// A scroll that ran into its scroller's limit moved what room there was, so
		// its reading may lower the scale and never raises or sets it.
		after, err := a.measure(ctx, target)
		if err != nil {
			return err
		}
		if after != nil && math.Abs(after.DeltaY) >= 1 {
			moved := plan.Box.Y - after.Box.Y
			read := wheelScaleFrom(a.wheelSent, moved)
			atLimit := plan.Room != nil && math.Abs(moved) >= *plan.Room-1
			if read != 0 && (!atLimit || (a.wheelScale != 0 && read < a.wheelScale)) {
				a.wheelScale = read
			}
		}
		// The probe is a person's first flick, not one of the passes.
		if !probe {
			i++
		}
	}
	return nil
}

// landed waits until the element stops moving, as a person waits for a scroll
// to land before aiming; a page that never stops is given landingLimit.
func (a *Actions) landed(ctx context.Context, target Target) error {
	deadline := a.host.Now() + landingLimit
	last, err := a.measure(ctx, target)
	if err != nil {
		return err
	}
	for a.host.Now() < deadline {
		if err := a.wait(ctx, landingEvery); err != nil {
			return err
		}
		plan, err := a.measure(ctx, target)
		if err != nil {
			return err
		}
		if (plan == nil) == (last == nil) && (plan == nil || plan.Box == last.Box) {
			return nil
		}
		last = plan
	}
	return nil
}
