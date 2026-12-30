# Run jobs on the host that can do them

Slug: rel-host-dispatch
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Run jobs on the host that can do them

Slug: rel-host-dispatch

Depends-on: rel-worker-defaults

### Problem
rel only knows its own machine. Work that needs another machine, such as browsing that only one machine should do, is started there by hand or with an ssh call per command, and a screenshot on one machine cannot be handed to the agent that runs there.

### Need
The user file lists other hosts: [hosts.<name>] with ssh = "<ssh destination>" and capabilities = ["<name>"]. Each such host runs rel serve and sets the capability maximums with its own rel capability add, so its queue holds no matter who asks.
rel job add, and a relajo_spawn tier, whose capability is not on this machine but is listed for a host, adds the job there with one ssh call; rel on that host queues and runs it locally. The first host by name with that capability is taken; with none, the job is refused. --cwd <path> says the directory on that host.
rel job add --attach <file>, repeatable, copies each file to that host with the job, into a folder of the job beside its database, and the job's prompt or command finds them in the directory named by RELAJO_ATTACHMENTS.
rel job list on the asking machine shows the host and state of such a job, and rel job stop stops it there. When it ends, the asking machine's rel serve learns it with at most one ssh call a minute per host and resumes the parent as for a local job.

### Acceptance
1. With a host listed for capability browser, rel job add --capability browser prints an id, the job runs on that host and not here, and rel job list shows the host.
2. With that host's maximum at 1, jobs added from two machines run one after the other.
3. A job added with --attach of an image finds the same bytes in RELAJO_ATTACHMENTS on that host.
4. rel job stop leaves no process of the job on that host.
5. When the job ends, its parent here is resumed once with the result.
6. A capability no host has is refused.
