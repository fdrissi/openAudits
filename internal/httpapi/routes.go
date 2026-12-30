package httpapi

import (
	"errors"
	"net/http"

	"audit/internal/access"
	"audit/internal/actions"
	"audit/internal/auth"
	"audit/internal/model"
)

// route is one address of the API. Its handler is one that says who may call it, so that this cannot be forgotten.
type route struct {
	pattern string
	guarded
}

// guarded is a handler that only the functions below make.
type guarded struct{ http.Handler }

// byPerson is a handler for a person with a session.
type byPerson = func(http.ResponseWriter, *http.Request, auth.User) error

// routes is every address of the API. With signedIn the handler looks at whose thing it is by itself.
func (s *server) routes() []route {
	return []route{
		{"GET /api/health", s.anyone(s.health)},
		{"POST /api/session", s.anyone(s.signIn)},
		{"DELETE /api/session", s.anyone(s.signOut)},
		{"GET /api/me", s.beforePassword(s.me)},
		{"PUT /api/me", s.signedIn(s.saveMe)},
		{"PUT /api/me/password", s.beforePassword(s.changePassword)},
		{"GET /api/password", s.anyone(s.passwordHelp)},
		{"POST /api/password/ask", s.anyone(s.askPassword)},
		{"POST /api/password/link", s.anyone(s.openPasswordLink)},
		{"PUT /api/password", s.anyone(s.usePasswordLink)},
		{"GET /api/people", s.may(s.listPeople, model.MayManagePeople)},
		{"GET /api/people/set-up", s.may(s.getPeopleSetUp, model.MayManagePeople)},
		{"PUT /api/people/{id}", s.may(s.savePerson, model.MayManagePeople)},
		{"GET /api/people/{id}/open", s.may(s.openWork, model.MayManagePeople)},
		{"PUT /api/people/{id}/disabled", s.may(s.disablePerson, model.MayManagePeople)},
		{"PUT /api/people/{id}/link/{mailId}", s.may(s.sendPersonLink, model.MayManagePeople)},
		{"PUT /api/roles/{id}", s.may(s.saveRole, model.MayManagePeople)},
		{"PUT /api/roles/{id}/archived", s.may(s.archiveRole, model.MayManagePeople)},
		{"PUT /api/access-rules/{id}", s.may(s.saveRule, model.MayManagePeople)},
		{"PUT /api/access-rules/{id}/archived", s.may(s.archiveRule, model.MayManagePeople)},
		{"PUT /api/owner", s.owner(s.handOver)},
		{"GET /api/bootstrap", s.signedIn(s.bootstrap)},
		{"PUT /api/sites/{id}", s.signedIn(s.saveSite)},
		{"GET /api/audits", s.signedIn(s.listAudits)},
		{"GET /api/audits/ids", s.signedIn(s.auditIDs)},
		{"GET /api/audits/choices", s.signedIn(s.auditChoices)},
		{"POST /api/audits/emails", s.signedIn(s.askEmails)},
		{"PUT /api/audits/emails", s.signedIn(s.emailAgain)},
		{"GET /api/audits/export", s.signedIn(s.exportAudits)},
		{"GET /api/audits/export/size", s.signedIn(s.exportSize)},
		{"GET /api/photos", s.may(s.listPhotos, model.MaySeeResults)},
		{"GET /api/photos/ids", s.may(s.photoIDs, model.MaySeeResults)},
		{"GET /api/photos/choices", s.may(s.photoChoices, model.MaySeeResults)},
		{"GET /api/photos/{id}/file", s.may(s.openPhoto, model.MaySeeResults)},
		{"GET /api/downloads", s.signedIn(s.listDownloads)},
		{"PUT /api/downloads/{id}", s.signedIn(s.askDownload)},
		{"DELETE /api/downloads/{id}", s.signedIn(s.removeDownload)},
		{"GET /api/downloads/{id}/file", s.signedIn(s.openDownload)},
		{"GET /api/audits/{id}", s.signedIn(s.report)},
		{"PUT /api/audits/{id}", s.signedIn(s.saveAudit)},
		{"DELETE /api/audits/{id}", s.signedIn(s.deleteAudit)},
		{"PUT /api/audits/{id}/answers/{questionId}", s.signedIn(s.saveAnswer)},
		{"PUT /api/audits/{id}/finish", s.signedIn(s.finishAudit)},
		{"GET /api/audits/{id}/report.pdf", s.signedIn(s.reportPDF)},
		{"GET /api/audits/{id}/approval", s.signedIn(s.getApproving)},
		{"PUT /api/audits/{id}/approvals/{round}", s.signedIn(s.decide)},
		{"GET /api/audits/{id}/sent-back", s.signedIn(s.getSentBack)},
		{"GET /api/audits/{id}/versions/{round}", s.signedIn(s.getVersion)},
		{"GET /api/audits/{id}/versions/{round}/files/{fileId}/{copy}", s.signedIn(s.openVersionFile)},
		{"POST /api/approve", s.anyone(s.openApprove)},
		{"GET /api/approve/{id}", s.byApproveLink(s.showApproving)},
		{"PUT /api/approve/{id}/approvals/{round}", s.byApproveLink(s.decideByLink)},
		{"GET /api/approve/{id}/files/{fileId}/{copy}", s.byApproveLink(s.openApprovePhoto)},
		{"GET /api/approve/{id}/logos/{logoId}", s.byApproveLink(s.openApproveLogo)},
		{"GET /api/audits/{id}/sends", s.signedIn(s.listSends)},
		{"PUT /api/audits/{id}/sends/{sendId}", s.signedIn(s.saveSend)},
		{"PUT /api/checklists/{id}/delivery", s.may(s.saveDelivery, model.MaySetUp)},
		{"PUT /api/checklists/{id}/design", s.may(s.saveDesign, model.MaySetUp)},
		{"PUT /api/audits/{id}/rebuilt", s.may(s.rebuildReport, model.MaySetUp)},
		{"GET /api/audits/{id}/details", s.may(s.getEditing, model.MaySetUp)},
		{"PUT /api/audits/{id}/details", s.may(s.editAudit, model.MaySetUp)},
		{"PUT /api/audits/archived", s.may(s.archiveAudits, model.MayRemoveAudits)},
		{"GET /api/audits/{id}/deletion", s.owner(s.getDeletion)},
		{"PUT /api/audits/{id}/deletion", s.owner(s.deleteForGood)},
		{"GET /api/setup", s.may(s.getSetUp, model.MaySetUp)},
		{"GET /api/setup/start", s.may(s.getStart, model.MaySetUp)},
		{"PUT /api/setup/start", s.may(s.putStartAway, model.MaySetUp)},
		{"PUT /api/setup/departments/{id}", s.may(s.saveDepartment, model.MaySetUp, model.MayEverywhere)},
		{"PUT /api/setup/departments/{id}/archived", s.may(s.archiveDepartment, model.MaySetUp, model.MayEverywhere)},
		{"PUT /api/setup/fixers/{id}", s.may(s.saveFixer, model.MaySetUp)},
		{"PUT /api/setup/fixers/{id}/archived", s.may(s.archiveFixer, model.MaySetUp)},
		{"PUT /api/setup/tags/{id}", s.may(s.saveTagCategory, model.MaySetUp, model.MayEverywhere)},
		{"PUT /api/setup/priorities/{id}", s.may(s.savePriority, model.MaySetUp)},
		{"PUT /api/setup/priorities/{id}/archived", s.may(s.archivePriority, model.MaySetUp)},
		{"PUT /api/setup/fields/{id}", s.may(s.saveField, model.MaySetUp)},
		{"PUT /api/setup/fields/{id}/archived", s.may(s.archiveField, model.MaySetUp)},
		{"PUT /api/setup/report-tags/{id}", s.may(s.saveReportTag, model.MaySetUp)},
		{"PUT /api/setup/report-tags/{id}/archived", s.may(s.archiveReportTag, model.MaySetUp)},
		{"GET /api/setup/approvals", s.may(s.getApprovalSetUp, model.MaySetUp, model.MayEverywhere)},
		{"PUT /api/setup/approvals/{id}", s.may(s.saveApprovalRule, model.MaySetUp, model.MayEverywhere)},
		{"PUT /api/setup/approvals/{id}/archived", s.may(s.archiveApprovalRule, model.MaySetUp, model.MayEverywhere)},
		{"POST /api/setup/approvals/{id}/check", s.may(s.checkApprovalRule, model.MaySetUp, model.MayEverywhere)},
		{"PUT /api/setup/weekly", s.may(s.switchWeekly, model.MaySetUp, model.MayEverywhere)},
		{"PUT /api/setup/branding", s.may(s.saveBranding, model.MaySetUp, model.MayEverywhere)},
		{"PUT /api/setup/logos/{id}", s.may(s.receiveLogo, model.MaySetUp)},
		{"GET /api/setup/sites", s.may(s.listSetUpSites, model.MaySetUp)},
		{"PUT /api/setup/sites/{id}", s.may(s.saveSetUpSite, model.MaySetUp)},
		{"PUT /api/setup/sites/{id}/archived", s.may(s.archiveSite, model.MaySetUp)},
		{"GET /api/setup/sites/template", s.may(s.importTemplate, model.MaySetUp)},
		{"POST /api/setup/sites/import/check", s.may(s.checkImport, model.MaySetUp)},
		{"POST /api/setup/sites/import/wrong", s.may(s.wrongRows, model.MaySetUp)},
		{"POST /api/setup/sites/import", s.may(s.importSites, model.MaySetUp)},
		{"GET /api/setup/checklists", s.may(s.listChecklists, model.MaySetUp)},
		{"GET /api/setup/starters", s.may(s.listStarters, model.MaySetUp)},
		{"GET /api/setup/checklists/template", s.may(s.checklistTemplate, model.MaySetUp)},
		{"POST /api/setup/checklists/file", s.may(s.lookAtFile, model.MaySetUp)},
		{"GET /api/setup/checklists/{id}/file", s.may(s.exportChecklist, model.MaySetUp)},
		{"PUT /api/setup/checklists/{id}", s.may(s.makeChecklist, model.MaySetUp)},
		{"PUT /api/setup/checklists/{id}/name", s.may(s.renameChecklist, model.MaySetUp)},
		{"PUT /api/setup/checklists/{id}/archived", s.may(s.archiveChecklist, model.MaySetUp)},
		{"GET /api/setup/checklists/{id}", s.may(s.getDraft, model.MaySetUp)},
		{"PUT /api/setup/checklists/{id}/draft", s.may(s.saveDraft, model.MaySetUp)},
		{"POST /api/setup/checklists/{id}/publish", s.may(s.publishChecklist, model.MaySetUp)},
		{"PUT /api/setup/pictures/{id}", s.may(s.receivePicture, model.MaySetUp)},
		{"GET /api/results/choices", s.may(s.resultChoices, model.MaySeeResults)},
		{"GET /api/results/trends", s.may(s.getTrends, model.MaySeeResults)},
		{"GET /api/results/trends/export", s.may(s.exportTrends, model.MaySeeResults)},
		{"GET /api/results/questions/{checklistId}/{questionId}", s.may(s.getQuestionResults, model.MaySeeResults)},
		{"GET /api/results/sites", s.may(s.latestBySite, model.MaySeeResults)},
		{"GET /api/results/repeats", s.may(s.repeatFailures, model.MaySeeResults)},
		{"GET /api/results/overview/export", s.may(s.exportOverview, model.MaySeeResults)},
		{"GET /api/results/insights", s.may(s.getInsights, model.MaySeeResults)},
		{"GET /api/schedule/next", s.signedIn(s.nextPlanned)},
		{"GET /api/schedule/week", s.signedIn(s.scheduleWeek)},
		{"GET /api/occurrences/{id}", s.signedIn(s.openOccurrence)},
		{"PUT /api/occurrences/{id}/person", s.signedIn(s.handOccurrence)},
		{"PUT /api/occurrences/{id}/skipped", s.signedIn(s.skipOccurrence)},
		{"GET /api/schedules", s.may(s.listSchedules, model.MaySetUp)},
		{"GET /api/schedules/choices", s.may(s.scheduleChoices, model.MaySetUp)},
		{"GET /api/schedules/template", s.may(s.scheduleTemplate, model.MaySetUp)},
		{"POST /api/schedules/import/check", s.may(s.checkSchedules, model.MaySetUp)},
		{"POST /api/schedules/import/wrong", s.may(s.wrongSchedules, model.MaySetUp)},
		{"POST /api/schedules/import", s.may(s.importSchedules, model.MaySetUp)},
		{"GET /api/schedules/{id}", s.may(s.getSchedule, model.MaySetUp)},
		{"PUT /api/schedules/{id}", s.may(s.saveSchedule, model.MaySetUp)},
		{"PUT /api/schedules/{id}/stopped", s.may(s.stopSchedule, model.MaySetUp)},
		{"POST /api/schedules/{id}/look", s.may(s.lookAtSchedule, model.MaySetUp)},
		{"GET /api/messages", s.may(s.listMessages, model.MayManagePeople)},
		{"GET /api/messages/places", s.may(s.messagePlaces, model.MayManagePeople)},
		{"GET /api/messages/places/{place}", s.may(s.messagePlace, model.MayManagePeople)},
		{"POST /api/messages/recipients", s.may(s.messageGoesTo, model.MayManagePeople)},
		{"GET /api/messages/{id}", s.may(s.getMessage, model.MayManagePeople)},
		{"PUT /api/messages/{id}", s.may(s.saveMessage, model.MayManagePeople)},
		{"DELETE /api/messages/{id}", s.may(s.deleteMessage, model.MayManagePeople)},
		{"PUT /api/messages/{id}/published", s.may(s.publishMessage, model.MayManagePeople)},
		{"PUT /api/messages/{id}/stopped", s.may(s.stopMessage, model.MayManagePeople)},
		{"PUT /api/messages/{id}/reminders/{reminderId}", s.may(s.remindOfMessage, model.MayManagePeople)},
		{"PUT /api/messages/{id}/days/{day}", s.signedIn(s.seenMessage)},
		{"GET /api/emails/failed", s.signedIn(s.failedEmails)},
		{"PUT /api/emails/again", s.signedIn(s.emailsAgain)},
		{"GET /api/logos/{id}", s.signedIn(s.openLogo)},
		{"GET /api/connections/proxy", s.owner(s.proxy)},
		{"GET /api/connections/mail", s.owner(s.connection)},
		{"PUT /api/connections/mail", s.owner(s.saveConnection)},
		{"DELETE /api/connections/mail", s.owner(s.removeConnection)},
		{"POST /api/connections/mail/test", s.owner(s.testMail)},
		{"GET /api/connections/storage", s.owner(s.listStorages)},
		{"PUT /api/connections/storage/{id}", s.owner(s.saveStorage)},
		{"DELETE /api/connections/storage/{id}", s.owner(s.removeStorage)},
		{"POST /api/connections/storage/{id}/test", s.owner(s.testStorage)},
		{"POST /api/connections/storage/{id}/use", s.owner(s.useStorage)},
		{"POST /api/connections/storage/move", s.owner(s.startMove)},
		{"DELETE /api/connections/storage/move", s.owner(s.stopMove)},
		{"GET /api/actions", s.signedIn(s.listActions)},
		{"GET /api/actions/choices", s.signedIn(s.actionChoices)},
		{"GET /api/actions/open-ones", s.signedIn(s.openActions)},
		{"GET /api/actions/export", s.signedIn(s.exportActions)},
		{"POST /api/actions/reminder", s.signedIn(s.askReminder)},
		{"PUT /api/actions/reminders/{id}", s.signedIn(s.sendReminder)},
		{"GET /api/actions/mine", s.signedIn(s.myActions)},
		{"GET /api/actions/{id}", s.signedIn(s.getAction)},
		{"PUT /api/actions/{id}", s.signedIn(s.saveAction)},
		{"PUT /api/actions/{id}/changes/{changeId}", s.signedIn(s.changeAction)},
		{"POST /api/fix", s.anyone(s.openFix)},
		{"GET /api/fix/{id}", s.byLink(s.showAction)},
		{"PUT /api/fix/{id}/changes/{changeId}", s.byLink(s.takeStep)},
		{"PUT /api/fix/{id}/files/{fileId}", s.byLink(s.saveFixPhoto)},
		{"PUT /api/fix/{id}/files/{fileId}/content", s.byLink(s.receiveFixPhoto)},
		{"DELETE /api/fix/{id}/files/{fileId}", s.byLink(s.removeFixPhoto)},
		{"GET /api/fix/{id}/files/{fileId}/{copy}", s.byLink(s.openFixPhoto)},
		{"PUT /api/files/{id}", s.signedIn(s.saveFile)},
		{"PUT /api/files/{id}/content", s.signedIn(s.receiveFile)},
		{"DELETE /api/files/{id}", s.signedIn(s.deleteFile)},
		{"GET /api/files/{id}/{copy}", s.signedIn(s.openFile)},
		{"GET /api/print/{id}", s.anyone(s.printing)},
		{"GET /api/print/{id}/files/{fileId}/{copy}", s.anyone(s.printingPhoto)},
		{"GET /api/print/{id}/logos/{logoId}", s.anyone(s.printingLogo)},
	}
}

// anyone passes on every request.
func (s *server) anyone(h func(http.ResponseWriter, *http.Request) error) guarded {
	return guarded{s.handle(h)}
}

// beforePassword passes on requests from a person with a session, also from one who has to choose a new password first.
// A client that says for whom it asks gets no answer for anyone else: a tab can still be open from before another person
// signed in.
func (s *server) beforePassword(h byPerson) guarded {
	return s.anyone(func(w http.ResponseWriter, r *http.Request) error {
		token := sessionToken(r)
		user, renewed, err := s.auth.Session(r.Context(), token)
		if errors.Is(err, auth.ErrNotSignedIn) {
			return errNotSignedIn
		}
		if err != nil {
			return err
		}
		if person := r.Header.Get("X-Person"); person != "" && person != user.ID {
			return errNotSignedIn
		}
		entry(r).userID = user.ID
		if renewed {
			s.setCookie(w, token)
		}
		return h(w, r, user)
	})
}

// signedIn passes on only requests from a person with a session and a password of their own.
func (s *server) signedIn(h byPerson) guarded {
	return s.beforePassword(func(w http.ResponseWriter, r *http.Request, user auth.User) error {
		if user.NewPassword {
			return errNewPassword
		}
		return h(w, r, user)
	})
}

// may passes on only what a person asks for who has these permissions.
func (s *server) may(h byPerson, needs ...model.May) guarded {
	return s.signedIn(func(w http.ResponseWriter, r *http.Request, user auth.User) error {
		if !access.Needs(needs).Met(user.Who.Access) {
			return errNotAllowed
		}
		return h(w, r, user)
	})
}

// owner passes on only what the owner of the company asks for.
func (s *server) owner(h byPerson) guarded {
	return s.signedIn(func(w http.ResponseWriter, r *http.Request, user auth.User) error {
		if !user.Who.IsOwner() {
			return errOwnerOnly
		}
		return h(w, r, user)
	})
}

// byLink passes on only requests from a window that opened a link to the action in the address.
func (s *server) byLink(h func(http.ResponseWriter, *http.Request, actions.Who) error) guarded {
	return s.anyone(func(w http.ResponseWriter, r *http.Request) error {
		cookie, err := r.Cookie(fixCookie)
		if err != nil {
			return errNoLink
		}
		who, err := s.actions.ByLink(r.Context(), cookie.Value, r.PathValue("id"))
		if errors.Is(err, actions.ErrNoLink) {
			return errNoLink
		}
		if err != nil {
			return err
		}
		return h(w, r, who)
	})
}
