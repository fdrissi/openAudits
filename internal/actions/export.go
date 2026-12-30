package actions

import (
	"cmp"
	"context"
	"encoding/json"
	"io"
	"slices"

	"audit/internal/model"
	"audit/internal/sheets"
)

// perRead is how many actions of an export are read at once. Nothing is held in the database while they are sent.
const perRead = 500

var exported = []sheets.Column{
	{Heading: "Action", Width: 40}, {Heading: "What to do", Width: 50}, {Heading: "Site", Width: 28}, {Heading: "Who fixes it", Width: 24},
	{Heading: "Status", Width: 20}, {Heading: "Overdue", Width: 10}, {Heading: "Priority", Width: 14}, {Heading: "Due", Width: 13},
	{Heading: "Asked for", Width: 13}, {Heading: "Given by", Width: 24}, {Heading: "Given", Width: 13}, {Heading: "Fixed", Width: 13}, {Heading: "Closed", Width: 13},
}

var statusNames = map[model.ActionStatus]string{
	model.ActionStatusOpen: "Open", model.ActionStatusInProgress: "In progress", model.ActionStatusWaiting: "Waiting for approval", model.ActionStatusClosed: "Closed",
}

// Export writes the actions that a filter shows, in the order of the list and at most MaxChosen of them. Which ones
// they are is decided at the start, and what each says is read shortly before it is sent. An error can come after a
// part of the file has gone out.
func (s *Service) Export(ctx context.Context, who Who, filter Filter, kind sheets.Kind, out io.Writer) error {
	days, err := s.days(ctx, s.db.Read, who.CompanyID)
	if err != nil {
		return err
	}
	ids, err := s.ids(ctx, who, days, filter, ` ORDER BY `+order(filter.Tab))
	if err != nil {
		return err
	}
	file, err := sheets.NewStream(out, kind, "Actions", exported)
	if err != nil {
		return err
	}
	defer file.Close()
	for some := range slices.Chunk(ids, perRead) {
		list, err := json.Marshal(some)
		if err != nil {
			return err
		}
		found, err := s.read(ctx, s.db.Read, who, days, ` AND a.id IN (SELECT value FROM json_each(?))`, string(list))
		if err != nil {
			return err
		}
		place := make(map[string]int, len(some))
		for i, id := range some {
			place[id] = i
		}
		slices.SortFunc(found, func(a, b action) int { return cmp.Compare(place[a.ID], place[b.ID]) })
		for _, a := range found {
			overdue := ""
			if late(a.ActionRow, s.now()) > 0 {
				overdue = "Yes"
			}
			if err := file.Add(a.Question, a.Text, a.SiteName, a.FixerName, statusNames[a.Status], overdue, a.PriorityName, sheets.Day(a.DueDate),
				sheets.Day(a.AskedDate), a.GiverName, sheets.Day(a.GivenOn), sheets.Day(a.FixedOn), sheets.Day(a.ClosedOn)); err != nil {
				return err
			}
		}
		if err := file.Flush(); err != nil {
			return err
		}
	}
	return file.Finish()
}
