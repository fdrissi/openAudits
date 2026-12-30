import { useEffect, useRef, useState } from 'react';
import { Link } from 'react-router';
import { accessIn, accessText, canGive, parts, rulesOf } from '../access';
import { ApiError, request } from '../api/client';
import type { DisablePerson, HandOver as HandOverBody, LinkMail, OpenWork, PeopleSetUp, PersonRow } from '../api/types';
import { may } from '../companies';
import { dayInWords, timeAt } from '../dates';
import { newId } from '../ids';
import { personDraft, savePerson, type PersonDraft } from '../people';
import { refresh, useSession } from '../session';
import { choices, counted } from '../setup';
import { list } from '../wording';
import { Button } from './Button';
import { CheckRow } from './CheckRow';
import { Notice } from './Notice';
import { PasswordField, shortestPassword } from './PasswordField';
import { placeOptions } from './PeopleSetUp';
import { Picker } from './Picker';
import { SelectField } from './SelectField';
import { ClosedPanel, Editor, Fold, useSaving, type Opened, type Opener } from './SetUp';
import { Sheet } from './Sheet';
import { TagPicker } from './TagPicker';
import { TextField } from './TextField';
import { ZonePicker } from './ZonePicker';

const shown = ['firstName', 'lastName', 'email', 'password', 'jobTitle', 'shortName', 'roleId', 'timeZone', 'parts', 'siteIds', 'checklistIds', 'tagIds'];

// Somebody whom this person can only see.
export function PersonShown({ row, onClose }: { row: PersonRow; onClose: () => void }) {
  return (
    <ClosedPanel title={row.name} onClose={onClose}>
      <p>
        {row.me ? (
          <>
            This is you. Change your name and password in{' '}
            <Link to="/settings" className="font-medium text-link underline">
              Settings
            </Link>
            . What you may do is changed by somebody else who manages people.
          </>
        ) : row.owner ? (
          'This is the owner of the app. Only they change their own account.'
        ) : (
          `${row.name} may do things that you may not do, or at other sites. Only the owner, or somebody who may do as much, can change them.`
        )}
      </p>
    </ClosedPanel>
  );
}

type Props = { opened: Opened<PersonRow>; opener: Opener<PersonRow>; known: PeopleSetUp; onChanged: () => void };

export function PersonEditor({ opened, opener, known, onChanged }: Props) {
  const { me } = useSession();
  const { id } = opened;
  // A link that is sent from here changes it.
  const [row, setRow] = useState(opened.row);
  const [before] = useState(() => personDraft(row));
  const [draft, setDraft] = useState(before);
  const saving = useSaving(shown);
  const { problems } = saving;
  const changed = JSON.stringify(draft) !== JSON.stringify(before);
  const name = `${draft.firstName.trim()} ${draft.lastName.trim()}`.trim();
  const owner = row?.owner ?? false;

  function change(part: Partial<PersonDraft>) {
    setDraft({ ...draft, ...part });
    saving.forget(...Object.keys(part), ...('welcome' in part ? ['password'] : []));
  }

  const save = () =>
    saving.run(async () => {
      const saved = await request<PersonRow>('PUT', `/api/people/${id}`, savePerson(draft, row));
      onChanged();
      opener.close(`${saved.name} saved.${!row && draft.welcome ? ' The welcome email is on its way.' : ''}`);
    });

  function cancel() {
    // It can have been saved although no answer came.
    if (saving.tried) onChanged();
    opener.close();
  }

  return (
    <Editor
      title={row?.name ?? 'New person'}
      saving={saving}
      changed={changed}
      unsaved={opener.unsaved}
      hold={opener.hold}
      onSave={() => void save()}
      onCancel={cancel}
      foot={
        row &&
        (owner ? (
          <HandOver
            onDone={(to) => {
              onChanged();
              opener.close(`${to} is the owner of the app now.`);
            }}
          />
        ) : (
          <Account
            row={row}
            mailServer={known.mailServer}
            saving={saving}
            onLink={setRow}
            onDone={(text) => {
              onChanged();
              opener.close(text);
            }}
          />
        ))
      }
    >
      <div className="grid grid-cols-2 items-start gap-3">
        <TextField label="First name" required autoComplete="off" maxLength={100} value={draft.firstName} error={problems.firstName} onChange={(firstName) => change({ firstName })} />
        <TextField label="Last name" autoComplete="off" maxLength={100} value={draft.lastName} error={problems.lastName} onChange={(lastName) => change({ lastName })} />
      </div>
      <TextField label="Email" required type="email" autoCapitalize="none" autoComplete="off" value={draft.email} error={problems.email} onChange={(email) => change({ email })} />
      {!row && (
        <div className="-mx-4 border-t border-hairline">
          <CheckRow
            name="Send welcome email"
            detail={known.mailServer ? 'With a link to choose a password' : 'No mail server is connected, so it only becomes a file on the server'}
            checked={draft.welcome}
            onChange={(welcome) => change({ welcome, password: '' })}
          />
        </div>
      )}
      {!row && !draft.welcome && <GivenPassword required value={draft.password} error={problems.password} onChange={(password) => change({ password })} />}
      <div className="grid grid-cols-[minmax(0,1fr)_6.5rem] items-start gap-3 max-[18rem]:grid-cols-1">
        <TextField label="Job title" autoComplete="off" value={draft.jobTitle} error={problems.jobTitle} onChange={(jobTitle) => change({ jobTitle })} />
        <TextField label="Short name" autoComplete="off" value={draft.shortName} error={problems.shortName} onChange={(shortName) => change({ shortName })} />
      </div>
      {!owner && (
        <SelectField
          label="Role"
          required
          options={[
            ...(draft.roleId ? [] : [{ value: '', label: 'Choose a role' }]),
            ...choices(
              known.roles.filter((role) => role.id === before.roleId || canGive(me.may, rulesOf(known.rules, role))),
              draft.roleId,
            ),
          ]}
          value={draft.roleId}
          error={problems.roleId}
          onChange={(roleId) => change({ roleId })}
        />
      )}
      <div role="group" aria-label="Time zone" data-wrong={problems.timeZone ? true : undefined} className="flex flex-col gap-2">
        <p className="font-medium">Time zone</p>
        <ZonePicker chosen={draft.timeZone} problem={problems.timeZone} onChoose={(timeZone) => change({ timeZone })} />
      </div>
      <Fold name="Tags" summary={draft.tagIds.length > 0 ? counted(draft.tagIds.length, 'tag') : 'No tags'} problem={!!problems.tagIds}>
        <TagPicker categories={known.tagCategories} use="people" chosen={draft.tagIds} onChange={(tagIds) => change({ tagIds })} />
        {problems.tagIds && <p className="text-small font-semibold text-fail">{problems.tagIds}</p>}
      </Fold>
      {row && !owner && (
        <Fold name="Password" summary={draft.password ? 'A new one' : 'Stays as it is'} problem={!!problems.password}>
          <GivenPassword value={draft.password} error={problems.password} onChange={(password) => change({ password })} />
        </Fold>
      )}
      {!owner && <Access draft={draft} before={before} known={known} name={name} problems={problems} onChange={change} />}
      {owner && <p className="rounded-control bg-tint px-4 py-3 text-small">You are the owner, so you may do everything, at all sites with all checklists.</p>}
    </Editor>
  );
}

type GivenProps = { required?: boolean; value: string; error: string | undefined; onChange: (password: string) => void };

function GivenPassword(props: GivenProps) {
  return <PasswordField label="Password" isNew hint={`At least ${shortestPassword} characters. They choose their own when they first sign in with it.`} {...props} />;
}

type AccessProps = {
  draft: PersonDraft;
  before: PersonDraft;
  known: PeopleSetUp;
  name: string;
  problems: Partial<Record<string, string>>;
  onChange: (part: Partial<PersonDraft>) => void;
};

// What the person can use and where, folded away, and all of it in one sentence.
function Access({ draft, before, known, name, problems, onChange }: AccessProps) {
  const access = accessIn(known, draft);
  const role = known.roles.find(({ id }) => id === draft.roleId);
  const limits = [draft.fixer && 'is a fixer', draft.keepsAudits && 'cannot delete audits', draft.needsApproval && 'needs approval'].filter((text) => text !== false);
  const picked = [draft.siteIds.length > 0 && counted(draft.siteIds.length, 'site'), draft.checklistIds.length > 0 && counted(draft.checklistIds.length, 'checklist')].filter((text) => text !== false);
  return (
    <>
      <Fold name="What they can use" summary={list(parts.filter(({ value }) => draft.parts.includes(value)).map(({ label }) => label)) || 'Nothing'} problem={!!problems.parts}>
        <div className="-mx-4 border-t border-hairline">
          {parts.map(({ value, label, detail }) => (
            <CheckRow
              key={value}
              name={label}
              detail={detail}
              checked={draft.parts.includes(value)}
              onChange={(on) => onChange({ parts: parts.map((part) => part.value).filter((one) => (one === value ? on : draft.parts.includes(one))) })}
            />
          ))}
        </div>
        <p className="text-small text-secondary">Only for what their role gives. Switched off here, it is off for them.</p>
        {problems.parts && <p className="text-small font-semibold text-fail">{problems.parts}</p>}
      </Fold>
      <Fold name="Sites and checklists" summary={picked.length > 0 ? `Only ${list(picked)}` : 'All that the role covers'} problem={!!(problems.siteIds || problems.checklistIds)}>
        <p className="-mt-2 text-small text-secondary">Pick some to let this person see less than their role covers.</p>
        <Picker
          label="Sites"
          many="sites"
          options={placeOptions(known.sites, before.siteIds)}
          chosen={draft.siteIds}
          error={problems.siteIds}
          empty="There are no sites yet."
          onChange={(siteIds) => onChange({ siteIds })}
        />
        <Picker
          label="Checklists"
          many="checklists"
          options={placeOptions(known.checklists, before.checklistIds)}
          chosen={draft.checklistIds}
          error={problems.checklistIds}
          empty="There are no checklists yet."
          onChange={(checklistIds) => onChange({ checklistIds })}
        />
      </Fold>
      <Fold name="Actions and audits" summary={list(limits).replace(/^./, (first) => first.toUpperCase()) || 'Nothing special'} problem={false}>
        <div className="-mx-4 border-t border-hairline">
          <CheckRow name="Also add as a fixer" detail="Can be given actions" checked={draft.fixer} onChange={(fixer) => onChange({ fixer })} />
          <CheckRow name="Cannot delete audits" checked={draft.keepsAudits} onChange={(keepsAudits) => onChange({ keepsAudits })} />
          <CheckRow name="Audits need approval" detail="By the owner, when no approval rule fits" checked={draft.needsApproval} onChange={(needsApproval) => onChange({ needsApproval })} />
        </div>
      </Fold>
      <Notice>{role ? accessText(name, access, known) : 'Choose a role to see here what this person can do.'}</Notice>
    </>
  );
}

const linkTexts: Record<LinkMail['kind'], string> = { welcome: 'The welcome email', forgotten: 'The email with a link' };

function linkText({ kind, status, reason, at }: LinkMail, timeZone: string): string {
  const when = new Date(at);
  switch (status) {
    case 'waiting':
      return `${linkTexts[kind]} is on its way.${reason ? ` ${reason}` : ''}`;
    case 'sent':
      return `${linkTexts[kind]} was sent on ${dayInWords(when, timeZone, true)} at ${timeAt(when, timeZone)}.`;
    case 'failed':
      return `${linkTexts[kind]} did not leave. ${reason}`;
    default:
      return `${linkTexts[kind]} was not sent, because a newer one took its place or the account changed.`;
  }
}

type AccountProps = { row: PersonRow; mailServer: boolean; saving: ReturnType<typeof useSaving>; onLink: (row: PersonRow) => void; onDone: (text: string) => void };

// The link for a password, and ending the access of a person or giving it back.
function Account({ row, mailServer, saving, onLink, onDone }: AccountProps) {
  const { me } = useSession();
  // The same id until it worked, so that asking twice sends one email.
  const mailId = useRef(newId());
  const [asking, setAsking] = useState(false);
  const { busy } = saving;

  const send = () =>
    saving.run(async () => {
      onLink(await request<PersonRow>('PUT', `/api/people/${row.id}/link/${mailId.current}`));
      mailId.current = newId();
    });

  const disable = (disabled: boolean) =>
    saving.run(async () => {
      await request<PersonRow>('PUT', `/api/people/${row.id}/disabled`, { disabled, rev: row.rev + 1 } satisfies DisablePerson);
      onDone(disabled ? `${row.name} is disabled.` : `${row.name} can sign in again.`);
    });

  if (row.disabled) {
    return (
      <div className="flex flex-col items-start gap-3">
        <p className="text-small text-secondary">This person is disabled and cannot sign in. Enabled again, they sign in with the password that they had.</p>
        <Button look="secondary" aria-disabled={busy} onClick={() => void disable(false)}>
          Enable again
        </Button>
      </div>
    );
  }
  return (
    <div className="flex flex-col items-start gap-3">
      <p aria-live="polite" className="text-small text-secondary">
        {row.link ? linkText(row.link, me.timeZone) : mailServer ? 'You can send them an email with a link to choose a password.' : 'No mail server is connected, so an email only becomes a file on the server.'}
      </p>
      <div className="flex flex-wrap gap-3">
        <Button look="secondary" aria-disabled={busy} onClick={() => void send()}>
          Send a link
        </Button>
        <Button look="text" aria-disabled={busy} onClick={() => setAsking(true)}>
          Disable this person
        </Button>
      </div>
      {asking && <Disable row={row} onClose={() => setAsking(false)} onDisable={() => void disable(true)} />}
    </div>
  );
}

// Says first what is still open.
function Disable({ row, onClose, onDisable }: { row: PersonRow; onClose: () => void; onDisable: () => void }) {
  const { me } = useSession();
  const [open, setOpen] = useState<OpenWork | null>(null);
  const [problem, setProblem] = useState('');
  useEffect(() => {
    request<OpenWork>('GET', `/api/people/${row.id}/open`).then(setOpen, (error: unknown) => {
      if (!(error instanceof ApiError)) throw error;
      setProblem(error.message);
    });
  }, [row.id]);

  const first = row.details!.firstName;
  return (
    <Sheet labelledBy="disable" onClose={onClose}>
      {(close) => (
        <>
          <h2 id="disable" className="text-section font-semibold break-words">
            {`Disable ${row.name}?`}
          </h2>
          <p>They are signed out everywhere at once, and their links stop working. Their audits and reports stay.</p>
          <div aria-live="polite" className="flex flex-col gap-3">
            {problem ? (
              <Notice look="problem">{problem}</Notice>
            ) : !open ? (
              <p className="text-small text-secondary">Looking for what is still open</p>
            ) : open.audits + open.actions + open.sites.count === 0 ? (
              <p className="text-small text-secondary">Nothing is open for them.</p>
            ) : (
              <ul className="flex list-disc flex-col gap-2 pl-5">
                {open.audits > 0 && <li>{`${counted(open.audits, 'planned audit')} ${open.audits === 1 ? 'is' : 'are'} only theirs, and nobody else gets ${open.audits === 1 ? 'it' : 'them'}. Change that in Schedule.`}</li>}
                {open.actions > 0 && (
                  <li>
                    {`${counted(open.actions, 'open action')} ${open.actions === 1 ? 'stays' : 'stay'} with them. `}
                    {may(me, 'see_all_actions') && (
                      <Link to={`/actions?${new URLSearchParams({ fixer: row.id })}`} className="font-medium text-link underline">
                        {`See the actions of ${first}`}
                      </Link>
                    )}
                  </li>
                )}
                {open.sites.count > 0 && <li>{`They are the usual fixer of ${sitesOf(open.sites)}.`}</li>}
              </ul>
            )}
          </div>
          <Button autoFocus onClick={close}>
            Keep them
          </Button>
          <Button
            look="secondary"
            disabled={!open}
            onClick={() => {
              close();
              onDisable();
            }}
          >
            {`Disable ${first}`}
          </Button>
        </>
      )}
    </Sheet>
  );
}

const sitesOf = ({ names, count }: OpenWork['sites']) => list(count > names.length ? [...names, counted(count - names.length, 'more site', 'more sites')] : names);

// Only the owner has this, at their own account.
function HandOver({ onDone }: { onDone: (to: string) => void }) {
  const { people, me } = useSession();
  const [asking, setAsking] = useState(false);
  const [personId, setPersonId] = useState('');
  const [password, setPassword] = useState('');
  const saving = useSaving(['personId', 'password']);
  const { problems, busy } = saving;
  const to = people.find(({ id }) => id === personId)?.name ?? '';

  const handOver = () =>
    saving.run(async () => {
      await request('PUT', '/api/owner', { personId, password } satisfies HandOverBody);
      await refresh();
      onDone(to);
    });

  return (
    <div className="flex flex-col items-start gap-3">
      <p className="text-small text-secondary">Every app has one owner. You can hand it over to somebody who can sign in.</p>
      <Button look="secondary" onClick={() => setAsking(true)}>
        Hand over the app
      </Button>
      {asking && (
        <Sheet
          labelledBy="hand-over"
          onClose={() => {
            setAsking(false);
            setPassword('');
            saving.forget('personId', 'password');
          }}
        >
          {(close) => (
            <form
              ref={saving.form}
              noValidate
              className="flex flex-col gap-4 *:empty:-mb-4"
              onSubmit={(e) => {
                e.preventDefault();
                void handOver();
              }}
            >
              <h2 id="hand-over" className="text-section font-semibold">
                Hand over the app
              </h2>
              <p>The new owner may do everything, also change your account and the connections. You become an Admin. Only they can give it back.</p>
              <SelectField
                label="New owner"
                required
                options={[...(personId ? [] : [{ value: '', label: 'Choose a person' }]), ...people.filter(({ id }) => id !== me.id).map(({ id, name }) => ({ value: id, label: name }))]}
                value={personId}
                error={problems.personId}
                onChange={(id) => {
                  setPersonId(id);
                  saving.forget('personId');
                }}
              />
              <PasswordField
                label="Your password"
                required
                value={password}
                error={problems.password}
                onChange={(value) => {
                  setPassword(value);
                  saving.forget('password');
                }}
              />
              <Notice look="problem">{saving.note}</Notice>
              <Button onClick={close}>Keep it</Button>
              <Button type="submit" look="secondary" disabled={!personId || !password} aria-disabled={busy}>
                {busy ? 'Handing over' : to ? `Hand over to ${to}` : 'Hand over'}
              </Button>
            </form>
          )}
        </Sheet>
      )}
    </div>
  );
}
