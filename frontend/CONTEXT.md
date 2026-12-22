# Frontend

The React admin UI for Launchbay. It speaks the backend's language; see `backend/CONTEXT.md` for the domain glossary. Only terms that exist purely in the UI belong here.

## Language

### Navigation

**Preferences**:
What one signed-in user has chosen for themselves, such as date format or where the app opens. Belongs to the person, not to the organization, which is why it lives outside the organization's part of the URL.
_Avoid_: settings, user settings, my settings

**Administration**:
The area where an organization's machinery is configured: its members, its API keys, its satellites, the services it is connected to, and in time the secret backends it offers. Named for the activity rather than the thing, because the organization also appears in the UI in a second role that is not administration. Satellites are reached from here and also from the primary navigation, because whether a satellite is online is operational state rather than configuration.
_Avoid_: org settings, organization detail, admin panel

**Member**:
A user of an organization, as Administration shows them: someone who can sign in to it. Someone becomes a member when an administrator adds them by their email, before they have ever signed in; their first sign-in at the identity provider links to them (see Linking in `backend/CONTEXT.md`). Nothing is sent to them. The API, the route and the code below the page still say user.
_Avoid_: invitee, invited user, account

**The organization's two roles**:
The organization is both the administrative boundary and the widest secret scope. The two are reached from different places on purpose. Administration covers the first. The second follows the rule every scope obeys: a scope's secrets are reached from that scope's own page, so an application's from its detail page, an application group's from the page listing its applications, and the organization's from the page listing its application groups. When something new is organization-level, this is the question to ask of it: is it machinery, or is it something the organization owns because it sits at the top of a scope chain.

### Deploy state

**Behind**:
A deploy target whose live version is older than the newest version live on any target of the same application. Judged against what is live, not against what is published, so publishing a version does not by itself put every target behind.
_Avoid_: drifted, stale, outdated

**Blocked**:
Of a deploy target, that the application's deployment requirements refuse the chosen version there, as the API judged it. The deploy dialog shows it with the deployment rule that refuses and why, and does not count it as eligible.
_Avoid_: disabled, forbidden, ineligible

**Forcible**:
Of a [[Blocked]] deploy target, that its application allows forced deploys, so it can still be chosen for one, with a reason. It is never eligible: it is ticked only on purpose.
_Avoid_: overridable, unblocked

**Eligible**:
Of a deploy target, that a chosen version could actually be deployed there: the combination is one the dimension group allows, no deploy is in flight on it, no deploy freeze covers it, no rollout has it locked, it is not [[Blocked]], and it is not already running that version. What the deploy dialog counts when it says how many targets are eligible.
_Avoid_: available, valid, deployable

**Live Deploy**:
A deploy that has not finished: pending, accepted, running or cancelling. What the application page shows in its side column, under any rollout that has not ended.
_Avoid_: run, live run, active run

**Held**:
Of a deploy target, that it cannot take a deploy right now for one of three reasons the page tells apart: a deploy is in flight on it ("Deploying…"), a deploy freeze covers it ("Frozen"), or a rollout has it locked ("In rollout"), as the backend's Deploy Freeze and Locked define. Wherever a deploy would be offered, a held target says which instead. When several are true, the first of those is said.
_Avoid_: busy (that is only the first reason), blocked (that is deployment requirements), disabled

### Dimensions

**Value Color**:
The swatch a dimension value is shown in wherever the UI renders a deploy target, such as "prod" in amber. One of a fixed set of named swatches, each with its own light and dark rendering. Owned by the dimension group, so it is the same for every user in the organization; suggested when the value is created and changeable afterwards.
_Avoid_: tag color, label color, environment color
