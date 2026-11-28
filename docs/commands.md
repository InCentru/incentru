# Commands

Every incentru command, with what it does and where to read more.

| Command | What it does |
|---|---|
| `demo` | Start Example Org's sample directory and helpdesk API on this machine and add them as connections. See Quickstart. |
| `up` | Enrol if needed, then run. Not enrolled and with no setup key, it runs standalone, without a control plane. |
| `connection list\|add\|set\|show\|remove\|test` | Keep connections on this node itself. See [Connections](connections.md#standalone-without-a-control-plane). |
| `client` | Open the InCentru Client, a local dashboard on 127.0.0.1. See [The InCentru Client](client.md). |
| `mcp` | Serve this node's connections to AI tools over MCP, on stdin and stdout. See [AI tools](ai-tools.md). |
| `setup [tool]` | List AI tools, or print (`--write`: add) the MCP configuration for one. See [AI tools](ai-tools.md). |
| `instructions` | Print a short guide for an AI tool's rules file (`--write`: put it in the file). See [AI tools](ai-tools.md). |
| `settings [masking\|history\|reveal\|workflows]` | Show or change this node's own settings, such as masking, how long reveals are kept and the organisation's workflows. See [Connections](connections.md#standalone-without-a-control-plane), [The InCentru Client](client.md) and [AI tools](ai-tools.md#the-organisations-workflows). |
| `activity check` | Check that the activity log and the lock refusal record were not changed, and print their heads. See [Checking the records](client.md#checking-the-records). |
| `locks try` | Show which recorded AI calls a lock or a flow would have refused, or keep trying locks from now on (`--from-now`). See [Trying a lock first](locks.md#trying-a-lock-first). |
| `locks trial` | Show what the locks being tried would have refused so far; `--turn-on` or `--stop` ends the trial. |
| `status` | Show the agent's identity and connection, or that it runs standalone. |
| `health` | Exit 0 if the agent reached the control plane recently, or runs standalone. For container and service probes. |
| `service install\|uninstall` | Install or remove the agent as a systemd service (Linux). |
| `preflight` | Check that this machine can reach the control plane (DNS, proxy, TLS). |
| `version` | Print the version. |
