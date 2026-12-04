package acceptance

import (
	"net/url"
	"testing"
)

// Dip and Pull-Up each have an Assisted exercise, whose weight is the assistance (less is stronger, and it is not
// weight lifted), and a Weighted one, whose weight is added to the body.

func catalogEntry(t *testing.T, token, slug string) Val {
	t.Helper()
	for _, e := range ok(t, get(t, "/exercises?q="+url.QueryEscape(slug), token)).JSON.Arr() {
		if e.Get("slug").Str() == slug {
			return e
		}
	}
	t.Fatalf("exercise %s not found", slug)
	return Val{}
}

func hasTag(e Val, tag string) bool {
	for _, id := range e.Get("variation_tag_ids").Arr() {
		if id.Str() == tag {
			return true
		}
	}
	return false
}

func TestAssistedAndWeightedDipsAndPullUpsAreInTheCatalog(t *testing.T) {
	t.Parallel()
	u := newUser(t, "dipper")
	machine := tagBySlug(t, u.Token, "machine")
	band := tagBySlug(t, u.Token, "resistance-band")

	for slug, kind := range map[string]string{
		"assisted-dip": "assisted_reps", "assisted-pull-up": "assisted_reps",
		"weighted-dip": "bodyweight_reps", "weighted-pull-up": "bodyweight_reps",
		"dip": "bodyweight_reps", "pull-up": "bodyweight_reps",
	} {
		str(t, slug+" kind", catalogEntry(t, u.Token, slug).Get("kind"), kind)
	}
	for _, slug := range []string{"assisted-dip", "assisted-pull-up"} {
		e := catalogEntry(t, u.Token, slug)
		isTrue(t, slug+" offers the machine", hasTag(e, machine))
		isTrue(t, slug+" offers a band", hasTag(e, band))
	}
	isTrue(t, "Dip no longer offers the machine", !hasTag(catalogEntry(t, u.Token, "dip"), machine))

	// The everyday names find them.
	str(t, "assisted pull up search", search(t, u.Token, "assisted+pull+ups").Idx(0).Get("slug"), "assisted-pull-up")
	str(t, "weighted dips search", search(t, u.Token, "weighted+dips").Idx(0).Get("slug"), "weighted-dip")
}

func TestAssistedProgressFavoursLessAssistanceAndAddsNoVolume(t *testing.T) {
	t.Parallel()
	u := newUser(t, "assisted")
	assisted := exerciseBySlug(t, u.Token, "assisted-pull-up")
	machine := tagBySlug(t, u.Token, "machine")

	a, b := daysAgo(10), daysAgo(3)
	logWorkout(t, u.Token, at(a, 9, 0), entry{exercise: assisted, tags: []string{machine}, sets: []map[string]any{kg(30, 8), kg(25, 6)}})
	logWorkout(t, u.Token, at(b, 9, 0), entry{exercise: assisted, tags: []string{machine}, sets: []map[string]any{kg(35, 10)}})

	p := ok(t, get(t, "/stats/exercises/"+assisted+"/progress?variant_key=machine", u.Token))
	str(t, "kind", p.Get("kind"), "assisted_reps")
	p0, p1 := p.Get("points").Idx(0), p.Get("points").Idx(1)
	num(t, "first session's least assistance", p0.Get("top_weight_kg"), 25)
	num(t, "second session's least assistance", p1.Get("top_weight_kg"), 35)
	null(t, "assistance adds no volume", p0.Get("volume_kg"))
	null(t, "and no e1RM", p0.Get("best_e1rm_kg"))
	num(t, "top reps", p1.Get("top_reps"), 10)

	r := p.Get("records")
	num(t, "weight record is the least assistance", r.Get("top_weight_kg").Get("value"), 25)
	str(t, "reached on the first session", r.Get("top_weight_kg").Get("date"), ymd(a))
	null(t, "no volume record", r.Get("best_volume_kg"))
	num(t, "reps record", r.Get("top_reps").Get("value"), 10)

	// The day's volume leaves assistance out, but still counts what was lifted alongside it.
	bench := exerciseBySlug(t, u.Token, "bench-press")
	c := daysAgo(1)
	logWorkout(t, u.Token, at(c, 9, 0),
		entry{exercise: assisted, sets: []map[string]any{kg(30, 8)}},
		entry{exercise: bench, sets: []map[string]any{kg(40, 5)}})
	d, found := dayEntry(consistency(t, u.Token), c)
	isTrue(t, "the day is listed", found)
	num(t, "volume counts only the bench press", d.Get("volume_kg"), 200)
	num(t, "both sets count as sets", d.Get("sets"), 2)
}
