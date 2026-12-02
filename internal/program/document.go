package program

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/smarniw/metamorphosis/internal/db"
	"github.com/smarniw/metamorphosis/internal/domain"
)

// The split file: one JSON document that names exercises and variations by their stable slugs, so it means the
// same thing in anyone's account. Importing makes a new split of the caller's; it never changes an existing one.
const (
	DocumentFormat  = "metamorph.split"
	DocumentVersion = 1

	maxDocExerciseName = 80
	maxDocTags         = 10
)

// Document is a split as a file.
type Document struct {
	Format      string
	Version     int
	Name        string
	Description *string
	Days        []DocumentDay
}

// DocumentDay is a day in a split file.
type DocumentDay struct {
	Name      string
	Exercises []DocumentExercise
}

// DocumentExercise is an exercise in a split file. Slug is nil for an exercise its owner made themselves: it is
// in the file for reading, and left out on import.
type DocumentExercise struct {
	Slug *string
	Name string
	Tags []string
	Targets
}

// Export is a split of the caller's as a file.
func (s *Service) Export(ctx context.Context, user, id uuid.UUID) (Document, error) {
	p, err := load(ctx, s.store, user, id)
	if err != nil {
		return Document{}, err
	}
	doc := Document{Format: DocumentFormat, Version: DocumentVersion, Name: p.Name, Description: p.Description, Days: make([]DocumentDay, 0, len(p.Days))}
	for _, d := range p.Days {
		day := DocumentDay{Name: d.Name, Exercises: make([]DocumentExercise, 0, len(d.Exercises))}
		for _, e := range d.Exercises {
			tags := make([]string, 0, len(e.Tags))
			for _, t := range e.Tags {
				tags = append(tags, t.Slug)
			}
			slices.Sort(tags)
			day.Exercises = append(day.Exercises, DocumentExercise{
				Slug: e.ExerciseSlug, Name: e.ExerciseName, Tags: tags,
				Targets: Targets{TargetSets: e.TargetSets, RepMin: e.RepMin, RepMax: e.RepMax, Notes: e.Notes},
			})
		}
		doc.Days = append(doc.Days, day)
	}
	return doc, nil
}

// checkDocument refuses a file that is not a valid split, with a message that says what is wrong. It returns the
// document with names tidied.
func checkDocument(doc Document) (Document, error) {
	if doc.Format != DocumentFormat {
		return doc, domain.Invalid("this is not a Metamorph split file")
	}
	if doc.Version < 1 {
		return doc, domain.Invalid("this is not a Metamorph split file")
	}
	if doc.Version > DocumentVersion {
		return doc, domain.Invalid("this file was made by a newer version of Metamorph: update the app to open it")
	}
	n, err := name("name", doc.Name, maxProgramName)
	if err != nil {
		return doc, err
	}
	doc.Name = n
	if doc.Description, err = text("description", doc.Description, maxDescription); err != nil {
		return doc, err
	}
	if len(doc.Days) == 0 {
		return doc, domain.Invalid("a split needs at least one day")
	}
	if len(doc.Days) > maxDays {
		return doc, domain.Invalid("a split can have at most %d days", maxDays)
	}
	days := make([]DocumentDay, 0, len(doc.Days))
	for i, d := range doc.Days {
		dn, err := name(fmt.Sprintf("day %d name", i+1), d.Name, maxDayName)
		if err != nil {
			return doc, err
		}
		if len(d.Exercises) > maxDayExercises {
			return doc, domain.Invalid("%s has more than %d exercises", dn, maxDayExercises)
		}
		exs := make([]DocumentExercise, 0, len(d.Exercises))
		for _, e := range d.Exercises {
			if utf8.RuneCountInString(e.Name) > maxDocExerciseName {
				return doc, domain.Invalid("an exercise name in %s is too long", dn)
			}
			if len(e.Tags) > maxDocTags {
				return doc, domain.Invalid("an exercise in %s has more than %d variations", dn, maxDocTags)
			}
			t, err := validTargets(e.Targets)
			if err != nil {
				return doc, domain.Invalid("%s: %s: %s", dn, label(e), err.Error())
			}
			e.Targets = t
			exs = append(exs, e)
		}
		days = append(days, DocumentDay{Name: dn, Exercises: exs})
	}
	doc.Days = days
	return doc, nil
}

func label(e DocumentExercise) string {
	switch {
	case strings.TrimSpace(e.Name) != "":
		return strings.TrimSpace(e.Name)
	case e.Slug != nil:
		return *e.Slug
	}
	return "an exercise"
}

// Import makes a new split of the caller's from a file. Exercises and variations are found by slug; one that is
// not in the catalog (or was the exporter's own) is left out, and each thing left out is reported.
func (s *Service) Import(ctx context.Context, user uuid.UUID, doc Document) (Program, []string, error) {
	doc, err := checkDocument(doc)
	if err != nil {
		return Program{}, nil, err
	}
	skipped := []string{}
	var id uuid.UUID
	err = s.tx(ctx, func(st Store) error {
		count, err := st.CountPrograms(ctx, user)
		if err != nil {
			return err
		}
		if count >= maxPrograms {
			return domain.Conflict("too_many_programs", "you have as many splits as you can keep: delete one first")
		}

		var wanted []string
		for _, d := range doc.Days {
			for _, e := range d.Exercises {
				wanted = append(wanted, e.Tags...)
			}
		}
		tagIDs := map[string]uuid.UUID{}
		if len(wanted) > 0 {
			rows, err := st.TagsBySlugs(ctx, wanted)
			if err != nil {
				return err
			}
			for _, r := range rows {
				tagIDs[r.Slug] = r.ID
			}
		}
		exerciseIDs := map[string]uuid.UUID{}
		missing := map[string]bool{}
		resolve := func(slug string) (uuid.UUID, bool, error) {
			if x, ok := exerciseIDs[slug]; ok {
				return x, true, nil
			}
			if missing[slug] {
				return uuid.Nil, false, nil
			}
			x, err := st.OfficialExerciseBySlug(ctx, &slug)
			if errors.Is(err, pgx.ErrNoRows) {
				missing[slug] = true
				return uuid.Nil, false, nil
			}
			if err != nil {
				return uuid.Nil, false, err
			}
			exerciseIDs[slug] = x
			return x, true, nil
		}

		id, err = st.InsertProgram(ctx, db.InsertProgramParams{UserID: user, Name: doc.Name, Description: doc.Description})
		if err != nil {
			return err
		}
		for i, d := range doc.Days {
			dayID, err := st.InsertProgramDay(ctx, db.InsertProgramDayParams{ProgramID: id, Name: d.Name, Position: int32(i + 1)}) //nolint:gosec // at most maxDays
			if err != nil {
				return err
			}
			position := int32(0)
			for _, e := range d.Exercises {
				if e.Slug == nil || strings.TrimSpace(*e.Slug) == "" {
					skipped = append(skipped, fmt.Sprintf("%s: %s was made by its owner, not from the exercise list, so it was left out", d.Name, label(e)))
					continue
				}
				exerciseID, found, err := resolve(*e.Slug)
				if err != nil {
					return err
				}
				if !found {
					skipped = append(skipped, fmt.Sprintf("%s: %s is not in the exercise list, so it was left out", d.Name, label(e)))
					continue
				}
				var tags []uuid.UUID
				for _, slug := range e.Tags {
					if t, ok := tagIDs[slug]; ok {
						tags = append(tags, t)
					} else {
						skipped = append(skipped, fmt.Sprintf("%s: %s: the variation %q is unknown, so it was left out", d.Name, label(e), slug))
					}
				}
				if tags == nil {
					tags = []uuid.UUID{}
				}
				position++
				xid, err := st.InsertProgramDayExercise(ctx, db.InsertProgramDayExerciseParams{
					ProgramDayID: dayID, ExerciseID: exerciseID, Position: position,
					TargetSets: e.TargetSets, RepMin: e.RepMin, RepMax: e.RepMax, Notes: e.Notes,
				})
				if err != nil {
					return err
				}
				if err := st.InsertProgramDayExerciseTags(ctx, db.InsertProgramDayExerciseTagsParams{ProgramDayExerciseID: xid, TagIds: tags}); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return Program{}, nil, err
	}
	p, err := load(ctx, s.store, user, id)
	return p, skipped, err
}
