package acceptance

import "testing"

// Back Extension is bodyweight (+ added weight) on the bench, but its Machine variation logs the weight stack, so an
// entry, a logged variant and a progress view of that variation all report weight_reps.

func TestAVariationThatLogsDifferentlyReportsItsOwnKind(t *testing.T) {
	t.Parallel()
	u := newUser(t, "hyper")
	backExt := exerciseBySlug(t, u.Token, "back-extension")
	machine := tagBySlug(t, u.Token, "machine")
	incline := tagBySlug(t, u.Token, "incline")

	wid := logWorkout(t, u.Token, at(daysAgo(3), 9, 0),
		entry{exercise: backExt, tags: []string{machine}, sets: []map[string]any{kg(40, 12)}},
		entry{exercise: backExt, tags: []string{incline}, sets: []map[string]any{kg(10, 15)}},
		entry{exercise: backExt, sets: []map[string]any{{"reps": 20}}})

	// The app shows the entry straight from the add response, so that must carry the variation's kind too.
	added := created(t, post(t, "/workouts/"+wid+"/exercises", u.Token, map[string]any{"exercise_id": backExt, "tag_ids": []string{machine}}))
	str(t, "added machine entry kind", added.Get("kind"), "weight_reps")
	noContent(t, del(t, "/workout-exercises/"+added.Get("id").Str(), u.Token))

	w := ok(t, get(t, "/workouts/"+wid, u.Token)).JSON
	kinds := map[string]string{}
	for _, we := range w.Get("exercises").Arr() {
		kinds[we.Get("variant_key").Str()] = we.Get("kind").Str()
	}
	eq(t, "machine entry kind", kinds["machine"], "weight_reps")
	eq(t, "incline entry kind", kinds["incline"], "bodyweight_reps")
	eq(t, "untagged entry kind", kinds[""], "bodyweight_reps")

	logged := map[string]string{}
	for _, it := range ok(t, get(t, "/stats/exercises", u.Token)).JSON.Arr() {
		logged[it.Get("variant_key").Str()] = it.Get("kind").Str()
	}
	eq(t, "logged machine variant kind", logged["machine"], "weight_reps")
	eq(t, "logged incline variant kind", logged["incline"], "bodyweight_reps")
	eq(t, "logged untagged kind", logged[""], "bodyweight_reps")

	path := "/stats/exercises/" + backExt + "/progress"
	str(t, "machine progress kind", ok(t, get(t, path+"?variant_key=machine", u.Token)).Get("kind"), "weight_reps")
	str(t, "incline progress kind", ok(t, get(t, path+"?variant_key=incline", u.Token)).Get("kind"), "bodyweight_reps")
	// Every variation at once mixes added weight with a stack: the exercise's own kind.
	str(t, "mixed all-variations kind", ok(t, get(t, path, u.Token)).Get("kind"), "bodyweight_reps")
	// A variant never logged still reports what it would record.
	str(t, "unlogged machine+single-leg kind",
		ok(t, get(t, path+"?variant_key=machine%2Bsingle-leg", u.Token)).Get("kind"), "weight_reps")
}

func TestAllVariationsReportTheKindTheyShare(t *testing.T) {
	t.Parallel()
	u := newUser(t, "machineonly")
	backExt := exerciseBySlug(t, u.Token, "back-extension")
	machine := tagBySlug(t, u.Token, "machine")

	// Only the machine was ever logged, so the screen asks for every variation and must still get weight_reps.
	logWorkout(t, u.Token, at(daysAgo(2), 9, 0), entry{exercise: backExt, tags: []string{machine}, sets: []map[string]any{kg(50, 10)}})
	p := ok(t, get(t, "/stats/exercises/"+backExt+"/progress", u.Token))
	str(t, "all-variations kind", p.Get("kind"), "weight_reps")
	null(t, "variant_key", p.Get("variant_key"))

	// Nothing logged at all: the exercise's own kind.
	fresh := newUser(t, "nohistory")
	str(t, "unlogged exercise kind",
		ok(t, get(t, "/stats/exercises/"+backExt+"/progress", fresh.Token)).Get("kind"), "bodyweight_reps")
}

func TestAPlannedVariationReportsItsOwnKind(t *testing.T) {
	t.Parallel()
	u := newUser(t, "planner")
	backExt := exerciseBySlug(t, u.Token, "back-extension")
	machine := tagBySlug(t, u.Token, "machine")

	p := newProgram(t, u.Token, "Pull")
	day := addDay(t, u.Token, p.Get("id").Str(), "Back")
	dayID := dayNamed(t, day, "Back").Get("id").Str()
	addPlanned(t, u.Token, dayID, map[string]any{"exercise_id": backExt, "tag_ids": []string{machine}})
	got := addPlanned(t, u.Token, dayID, map[string]any{"exercise_id": backExt, "tag_ids": []string{}})

	exs := dayNamed(t, got, "Back").Get("exercises")
	arrayLen(t, "planned exercises", exs, 2)
	str(t, "planned machine kind", exs.Idx(0).Get("kind"), "weight_reps")
	str(t, "planned untagged kind", exs.Idx(1).Get("kind"), "bodyweight_reps")

	// Starting the day copies the variation, and the workout's entries report the kind it logs as.
	w := created(t, post(t, "/program-days/"+dayID+"/start", u.Token, map[string]any{}))
	str(t, "started machine kind", w.Get("exercises").Idx(0).Get("kind"), "weight_reps")
	str(t, "started untagged kind", w.Get("exercises").Idx(1).Get("kind"), "bodyweight_reps")
}
