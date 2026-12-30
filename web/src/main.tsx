import { StrictMode, type ComponentType } from 'react';
import { createRoot } from 'react-dom/client';
import { createBrowserRouter, Navigate, Outlet, ScrollRestoration, useLocation, useNavigation } from 'react-router';
import { RouterProvider } from 'react-router/dom';
import { useConnection } from './connection';
import { Audits } from './screens/Audits';
import { NotFound, Problem } from './screens/Problem';
import { SignIn } from './screens/SignIn';
import { Today } from './screens/Today';
import { startWorker } from './scaling';
import { followOtherWindows, loadSession, lookForServer, signInAddress } from './session';
import { sendAtGoodMoments } from './store/sending';
import './theme.css';
import { keepApp } from './updates';

// Around every screen behind sign-in. When the server no longer knows the person they sign in again, except in
// an audit: that goes on, and is sent later.
function SignedIn() {
  const { signedOut } = useConnection();
  const here = useLocation();
  // Where the person is going, when that screen is still loading.
  const location = useNavigation().location ?? here;
  if (signedOut && !location.pathname.startsWith('/audits/')) return <Navigate to={signInAddress(location)} replace />;
  return <Outlet />;
}

// Screens that come in one part, each by its name.
function from<Name extends string>(load: () => Promise<Record<Name, ComponentType>>) {
  return (name: Name) => async () => ({ Component: (await load())[name] });
}

// Every screen for doing an audit, in one part that comes after the first screen. After that it is there with no
// signal too. Whoever opens one of them needs the report, sending it and the settings later, also when the signal is
// gone by then.
const loadSteps = () => import('./steps');
const loadReport = () => import('./screens/Report');
const loadSettings = () => import('./screens/Settings');
const loadSend = () => import('./screens/SendReport');
const loadMessages = () => import('./screens/Messages');
const loadAction = () => import('./screens/Action');
const loadAnnotate = () => import('./screens/Annotate');
const step = from(() => {
  Promise.all([loadReport(), loadSettings(), loadSend(), loadMessages(), loadAction(), loadAnnotate()]).catch(() => {}); // asked again when somebody opens one of them
  return loadSteps();
});
const peopleTab = from(() => import('./peopleTabs'));
const ruleTab = from(() => import('./ruleTabs'));
const password = from(() => import('./screens/Passwords'));

const router = createBrowserRouter([
  {
    ErrorBoundary: Problem,
    HydrateFallback: () => null,
    Component: () => (
      <>
        <Outlet />
        <ScrollRestoration />
      </>
    ),
    children: [
      { path: '/sign-in', Component: SignIn },
      { path: '/forgotten', lazy: password('Forgotten') },
      { path: '/password', lazy: password('ByPasswordLink') },
      { path: '/new-password', lazy: password('NewPassword') },
      {
        loader: loadSession,
        // Asked again on every move, so that an expired session shows at once and the lists are fresh.
        shouldRevalidate: () => true,
        Component: SignedIn,
        children: [
          { path: '/', Component: Today },
          { path: '/start', lazy: step('StartAudit') },
          { path: '/start/:id', lazy: step('StartPlanned') },
          { path: '/audits', Component: Audits },
          { path: '/audits/:id/report', lazy: from(loadReport)('Report') },
          { path: '/audits/:id/approve', lazy: async () => ({ Component: (await import('./screens/Approve')).Approve }) },
          { path: '/audits/:id/send', lazy: from(loadSend)('SendReport') },
          {
            path: '/audits/:id',
            lazy: step('OpenAudit'),
            children: [
              { index: true, lazy: step('Runner') },
              { path: 'action/:questionId', lazy: step('CreateAction') },
              { path: 'photo/:fileId', lazy: from(loadAnnotate)('Annotate') },
              { path: 'sign-off', lazy: step('SignOff') },
              { path: 'review', lazy: step('Review') },
            ],
          },
          { path: '/actions', lazy: step('Actions') },
          { path: '/actions/:id', lazy: from(loadAction)('Action') },
          { path: '/insights', lazy: async () => ({ Component: (await import('./screens/Insights')).Insights }) },
          { path: '/messages', lazy: from(loadMessages)('Messages') },
          { path: '/settings', lazy: from(loadSettings)('Settings') },
          // The web screens load when they are opened, never with the phone screens.
          { path: '/reports', lazy: async () => ({ Component: (await import('./screens/Reports')).Reports }) },
          { path: '/overview', lazy: async () => ({ Component: (await import('./screens/Overview')).Overview }) },
          { path: '/overview/repeats', lazy: async () => ({ Component: (await import('./screens/Repeats')).Repeats }) },
          { path: '/trends', lazy: async () => ({ Component: (await import('./screens/Trends')).Trends }) },
          { path: '/trends/questions/:checklistId/:questionId', lazy: async () => ({ Component: (await import('./screens/QuestionTrends')).QuestionTrends }) },
          { path: '/photos', lazy: async () => ({ Component: (await import('./screens/Photos')).Photos }) },
          { path: '/get-started', lazy: async () => ({ Component: (await import('./screens/GetStarted')).GetStarted }) },
          { path: '/schedule', lazy: async () => ({ Component: (await import('./screens/Week')).Week }) },
          { path: '/schedule/all', lazy: async () => ({ Component: (await import('./screens/Schedules')).Schedules }) },
          { path: '/schedule/new', lazy: async () => ({ Component: (await import('./screens/Schedule')).NewSchedule }) },
          { path: '/schedule/:id', lazy: async () => ({ Component: (await import('./screens/Schedule')).Schedule }) },
          { path: '/checklists', lazy: async () => ({ Component: (await import('./screens/Checklists')).Checklists }) },
          { path: '/checklists/:id', lazy: async () => ({ Component: (await import('./screens/Builder')).Builder }) },
          { path: '/sites', lazy: async () => ({ Component: (await import('./screens/Sites')).Sites }) },
          { path: '/sites/departments', lazy: async () => ({ Component: (await import('./screens/Departments')).Departments }) },
          { path: '/sites/fixers', lazy: async () => ({ Component: (await import('./screens/Fixers')).Fixers }) },
          { path: '/sites/tags', lazy: async () => ({ Component: (await import('./screens/Tags')).Tags }) },
          { path: '/people', lazy: peopleTab('People') },
          { path: '/people/roles', lazy: peopleTab('Roles') },
          { path: '/people/access-rules', lazy: peopleTab('AccessRules') },
          { path: '/people/contacts', lazy: peopleTab('Contacts') },
          { path: '/rules', lazy: ruleTab('Priorities') },
          { path: '/rules/audits', lazy: ruleTab('AuditApprovals') },
          { path: '/rules/fixes', lazy: ruleTab('FixApprovals') },
          { path: '/rules/reminders', lazy: ruleTab('Reminders') },
          { path: '/rules/fields', lazy: ruleTab('ExtraFields') },
          { path: '/rules/tags', lazy: ruleTab('ReportTags') },
          { path: '/branding', lazy: async () => ({ Component: (await import('./screens/Branding')).Branding }) },
          { path: '/report-design', lazy: async () => ({ Component: (await import('./screens/ReportDesign')).ReportDesign }) },
          { path: '/messages/write', lazy: async () => ({ Component: (await import('./screens/WebMessages')).WebMessages }) },
          { path: '/connections', lazy: async () => ({ Component: (await import('./screens/Connections')).Connections }) },
        ],
      },
      {
        path: '/print/marks',
        lazy: async () => {
          const { loadMarks, MarksAlone } = await import('./screens/Print');
          return { loader: loadMarks, Component: MarksAlone };
        },
      },
      {
        path: '/print/:id',
        lazy: async () => {
          const { loadPrint, Print } = await import('./screens/Print');
          return { loader: loadPrint, Component: Print };
        },
      },
      { path: '*', Component: NotFound },
    ],
  },
]);

sendAtGoodMoments();
lookForServer();
followOtherWindows();
// The page that is printed needs neither.
if (!location.pathname.startsWith('/print/')) {
  addEventListener('load', () => {
    // Without a signal it is asked again when somebody opens one of them.
    loadSteps().catch(() => {});
    startWorker();
    void keepApp();
  });
}

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <RouterProvider router={router} />
  </StrictMode>,
);
