---
tracker:
  kind: linear
  endpoint: https://api.linear.app/graphql
  api_key: $LINEAR_API_KEY
  project_slug: example
  required_labels: [symphony]
  active_states: [Todo, In Progress]
  terminal_states: [Done, Cancelled, Canceled, Closed, Duplicate]
polling:
  interval_ms: 30000
workspace:
  root: ./workspaces
hooks:
  timeout_ms: 60000
  after_create: |
    git clone "$SYMPHONY_REPOSITORY_URL" .
agent:
  max_concurrent_agents: 2
  max_turns: 20
  max_retry_backoff_ms: 300000
codex:
  command: codex app-server
  read_timeout_ms: 30000
  turn_timeout_ms: 3600000
  stall_timeout_ms: 300000
---
Work on issue {{ issue.identifier }}: {{ issue.title }}

{{ issue.description }}
