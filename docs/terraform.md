# Terraform and pull requests

## Terraform import

`archgopher tf` evaluates HCL statically with
[hashicorp/hcl](https://github.com/hashicorp/hcl) and
[go-cty](https://github.com/zclconf/go-cty). It runs without `terraform init`,
without state and without cloud credentials, so it also works on a pull request.

- **Values.** Variables (defaults, `terraform.tfvars`, `*.auto.tfvars`,
  `--var-file`, `--var`), locals, module inputs and outputs, `count`,
  `for_each`, conditionals and the common built-in functions are evaluated.
  A null given to a variable declared `nullable = false` takes its default,
  as in Terraform.
  A resource whose `count` is 0 disappears, and so does a module. Otherwise
  the counts become the node's `instances`, multiplied through the modules
  around it; `tf --merge` keeps a count you wrote where Terraform cannot know
  one before apply. Every instance is evaluated: instances the scouter reads alike are one
  node, and ones it reads differently (a `for_each` over plans of different
  sizes) are one node each, `app-web` for `aws_instance.app["web"]`, with the
  load coming in shared out by instances. Names and tags that differ do not
  split a node.
- **Unknowns.** Values that exist only after apply (ARNs, IDs) stay unknown.
  Edges do not need them: they come from references. A reference to an
  argument another resource sets in the configuration is known, as it is to
  `terraform plan`: an instance whose `engine = aws_rds_cluster.db.engine`
  reads the cluster's literal, and a `count` that compares it is decided.
  Only a resource without `count` or `for_each` is read this way; an index
  into a counted resource is seldom a literal, so those stay unknown.
- **Edges.** A node that references another node calls it (a Lambda whose
  environment names a table). Helper resources connect nodes (API Gateway
  integrations, event source mappings, EventBridge targets, S3
  notifications). A helper that bills on its own sits on the path instead:
  an SNS subscription is a node between its topic and its endpoint, and a resource
  that sits between two others (an EventBridge pipe, a Firehose stream or Flink
  SQL application reading Kinesis) is fed by its source and calls its target. IAM policies attached to a node's role add edges with
  kinds: `dynamodb:PutItem` becomes a `write` edge, `s3:GetObject` a `read`
  edge. Policies written with `jsonencode`, `aws_iam_policy_document` and
  `dynamic "statement"` blocks fed from module variables are all followed
  element by element.
- **What the configuration calls but does not own.** A policy whose
  `Resource` is an ARN written out (or built from variables), or `*`, names
  something outside the configuration: a foundation model, a guardrail or a
  bucket in another account, a queue another team made. Each becomes a stub
  node of the catalog type whose ARN shape it fits (`arns:` in
  `resource.yaml`, `bedrock:foundation-model/*`, `s3:*`), with no `address`,
  its numbers left `null` for `gaps`, and a kinded edge from the caller. A
  `choice` assumption whose option appears in the ARN is filled (the model id
  in a model ARN), and the ARNs of one model are one node. `*` makes a stub
  only for a type that is never a Terraform resource (`external: true`) and
  only when the actions carry load (`bedrock:InvokeModel`; `logs:*` makes
  nothing). An ARN that names nothing past the pattern's own words
  (`foundation-model/*`) is the same stub as `*`. The note names the ARN and
  its account. `tf --merge` folds a stub into the node people already placed
  for it: the same id, or the one node of its type whose assumptions agree
  with what was read (the model id); a stub that cannot tell which of several
  hand-placed nodes it is, or says nothing to tell them apart, is left out
  with a warning rather than doubling them.
- **Entries.** Front doors nobody calls (CloudFront, API Gateway, load
  balancers, Cognito, Lambda function URLs) get a shared `users` entry.
  Schedules (EventBridge rules and schedules, Cloud Scheduler jobs) become
  the node's `traffic` as written, so a changed schedule follows on merge.
- **Workflows.** Where a workflow's definition decides its bill, the
  definition is counted on import, and an assumption that corrects the
  count (`overrides:` in `resource.yaml`) is listed by `gaps` for as long
  as it is set, so a correction never silently outlives the definition it
  corrected. A standard Step Functions workflow's definition is
  counted on import: the transitions of its longest path, start and end
  included (`transitions`), and those each item of an inline Map runs
  (`transitionsPerItem`, multiplied by the `itemsPerMap` assumption). The
  definition is read whether it is written with `jsonencode`, a heredoc,
  `file` or `templatefile`, through locals and module variables, with ARNs
  known only after apply. A `jsonencode` document is read part by part:
  `merge()` merges what its arguments hold, and a conditional takes the
  branch its condition selects, or the larger branch when the condition is
  known only after apply (an optional tail of states), so a conditional whose
  branches HCL cannot unify does not lose the definition. A Choice takes its longest branch; retries and
  Catch paths are left out. States that loop, a Map inside another and a
  distributed Map are reported, and `transitionsPerExecution` is asked
  for instead; set it to override the count. A Logic Apps Consumption
  workflow counts its trigger and the actions that name it
  (`azurerm_logic_app_action_*`, `azurerm_logic_app_trigger_*`, custom
  bodies included): built-in actions and managed connector calls per run, a
  condition or switch by its longest branch. Loops and workflows defined
  outside Terraform ask for `builtInActionsPerRun`.
- **Boundaries.** A node that references a security group, subnet or subnet
  group leading to a VPC (an `aws_vpc`, a VNet, a Google Cloud network, managed
  or looked up with a data source) sits in that VPC's frame. Only placement
  attributes (`vpc_config`, `subnet_ids`, `network_configuration`, ...) are
  followed from the node, and never through another node, so a function that
  calls a database is not placed in the database's VPC. Modules that each look
  up the same VPC share one frame. Subnets and Availability Zones are not
  frames: resources usually span several.
- **Forwarding.** A call to some nodes also reaches the node they name
  (`forward:` in `resource.yaml`): an app that names a Cosmos DB container
  calls the container, which checks its own throughput, and the account,
  which bills serverless request units.
- **Mentions.** A reference to a CloudFront distribution (a callback URL, a
  link in an invitation email) is a mention, not a call, and makes no edge.
- **Resources that are off.** Resources and modules whose `count` or
  `for_each` is 0 with the current variables are listed in a warning, grouped
  by the root variables that decide it (followed back through module
  arguments and locals), with the `--var` that would bring them in. A module
  switched on only by a value the pipeline passes (an image URI) is the
  common case.
- **Modules.** Local sources are read directly. Registry and git sources are
  read from `.terraform/modules` when `terraform init` has run; otherwise they
  are reported and skipped.
- **Cycles** (a callback URL, mutual references) are broken by dropping the
  closing edge, with a warning.

Resource types that should be nodes but have no scouter yet still become
nodes: they pass load through and appear in the report as skipped.

Every import ends with its coverage, the way Infracost counts resources:

```text
59 resources read, 109 free, 1 without a price yet: aws_appsync_graphql_api
```

Free resources cost nothing by themselves (roles, policies, rules,
associations) or only connect or place nodes (integrations, networks drawn as
frames). The list of free types per provider is `catalog/<provider>/free.txt`,
taken from Infracost's (Apache License 2.0); they never become nodes. The web
UI shows the same line under Problems after an import.

## Pull requests

`archgopher diff <before> <after>` reads two declarations, or two Terraform
directories folded into `--spec`, and writes what changed: monthly cost per
node and per cost line, tightest headroom, path p99 and availability, with
alerts for a node that goes over or under 20% of its capacity at peak or stops
reading. `--json` gives the same for machines.

```sh
archgopher diff --spec app.scouter.yaml ../main/infra ./infra
```

The repository is also a GitHub Action that posts the diff on a pull request
and keeps one comment up to date:

```yaml
on: pull_request
permissions:
  contents: read
  pull-requests: write
jobs:
  archgopher:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - uses: O6lvl4/archgopher@main
        with:
          terraform-dir: infra
          declaration: infra/app.scouter.yaml   # each side uses its own version
```

It builds archgopher from the action's source, checks out the base commit
next to the head, builds a declaration on each side (`tf --merge`), and writes
the diff to the comment and the job summary. Outputs `before-usd`,
`after-usd` and `delta-usd` let a later step fail a pull request over a
budget. No cloud credentials are needed.
