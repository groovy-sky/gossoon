# Security

## Trust boundary

Trusted:

- protected `main` workflows, controller, schemas, prompts, profiles, policy,
  and reviewed locks;
- the released controller/verifier images;
- short-lived GitHub App credentials in the `gossoon-persist` Environment;
- issue label signals from users with repository triage rights;
- human approval decisions;
- the state ref after optimistic concurrency validation.

Untrusted:

- task and issue text;
- source comments and candidate files;
- model reasoning, structured output, tool arguments, and reviews;
- generated acceptance tests and reports;
- Actions artifacts and all artifact-provided metadata.

No untrusted value overrides controller policy or selects an arbitrary command.

Issue text is parsed only by `task-from-issue` from the event file and is
frozen on the state branch during planning. Workflows never interpolate issue
body or title into shell scripts. Applying a trigger label requires repository
triage rights or higher; `gossoon:plan` and `gossoon:approved` additionally
require a role listed in `policy/approvals.json`.

## GitHub configuration

Configure two Environments:

- `ghcr-publish`: restricted to protected `main`, required for GHCR publishing.
- `gossoon-persist`: restricted to protected `main`, with required reviewer
  protection for consequential approval and persistence actions.

Create a GitHub App with only:

- Actions: read;
- Contents: read/write;
- Pull requests: read/write.
- Issues: read/write.

Do **not** grant Workflows permission or a bypass of `main` branch protection.
Store its private key as `GOSSOON_APP_PRIVATE_KEY` in `gossoon-persist`, and
store its app ID as `GOSSOON_APP_ID`. Never store the key as a plain repository
secret.

No second workflow-maintenance App is needed. The controller no longer
dispatches workflows and there is no generated task dropdown.

Add repository rulesets so only the persistence App may write:

- `gossoon/state/**`;
- `agent/**`.

Prevent force deletion and direct unauthenticated ref creation. Protect `main`
from the App and contributors. Push-triggered validation excludes the two
agent ref namespaces.

## Candidate execution boundary

`verify-candidate.yml` has no GitHub permissions and passes no checkout token.
It runs the candidate through a configured GHCR verifier container with:

- `--network=none`;
- `--cap-drop=ALL`;
- `--security-opt=no-new-privileges`;
- a read-only root filesystem;
- only bounded temporary writable mounts;
- trusted policy mounted read-only;
- no Docker socket or host home mount.

Image references may use tags (including implicit `latest`) or SHA-256
digests. Prefer digest pins for the controller, verifier, models, and runtime:
a mutable tag trusts whoever can update that tag and can change between jobs
without a deployment-variable update.

The controller rejects path traversal, absolute paths, symlinks, protected
paths, stale revisions, duplicate/ambiguous replacements, over-limit files,
and check IDs outside the assigned step.

Offline Go verification starts with an empty/isolated module cache. The initial
candidate therefore uses standard-library-only code unless all required modules
are vendored and reviewed. Candidate branches cannot add a root `go.mod` or
`go.sum`, and network access is unavailable during checks, so dependency
downloads cannot bypass the policy.

This is a process/container isolation boundary, not a hardware hypervisor
boundary. Reassess the boundary before allowing dependencies or fixtures that
load native code, invoke kernel interfaces, or require privileged access.

## Artifact policy

Artifacts are bounded and treated as evidence proposals. The trusted persistence
job rechecks schemas, frozen hashes, branch heads, candidate tree hashes, and
protected-path identity before commit. Artifact names and metadata never choose
a workflow, branch, command, or file path. If retained evidence expires, the
candidate must be reverified before acceptance.

## Prompt injection

All task and repository content is placed in separate user/data fields and is
never interpolated into system prompts. The model has no authoritative state
transition, token, shell, or Git mutation tool. Tool permissions are enforced
in Go and independently by workflow/job boundaries.
