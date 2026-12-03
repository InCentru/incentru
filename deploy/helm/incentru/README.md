# incentru Helm chart

Runs `incentru up` in Kubernetes, connected to InCentru Cloud. Each replica is its own node: it
enrols once with the setup key and keeps its identity on its own volume, so a restarted pod comes
back as the same node.

```sh
helm install incentru ./deploy/helm/incentru --set setupKey='<setup key>'
```

## Values

| Value | Default | What it does |
| --- | --- | --- |
| `setupKey` | `""` | The setup key from the console (Nodes → Add a node). Needed until each replica has enrolled. |
| `existingSecret`, `existingSecretKey` | `""`, `setup-key` | An existing Secret holding the setup key, instead of `setupKey`. |
| `replicas` | `1` | Number of nodes. More than one needs a setup key that allows that many uses. |
| `image.repository`, `image.tag` | `ghcr.io/incentru/incentru`, the appVersion | The image. |
| `env` | `{}` | Further settings as environment variables, e.g. `INCENTRU_SLOTS`. |
| `selfUpdate` | `false` | Whether the node updates itself to the release InCentru Cloud offers. |
| `locks` | `{}` | Node locks, the lock file's JSON as a YAML map (see [docs/locks.md](../../../docs/locks.md)). |
| `ca.configMap`, `ca.key` | `""`, `ca.crt` | A ConfigMap with a CA certificate the node trusts on top of the system's. |
| `hostAliases` | `[]` | Names the pod resolves itself. |
| `persistence.size`, `persistence.storageClass` | `64Mi`, `""` | The volume that holds the node's identity. |
| `networkPolicy.*` | off | A NetworkPolicy for the pods, below. |

`resources`, `nodeSelector`, `tolerations`, `affinity`, `podAnnotations` and `imagePullSecrets` work
as usual. [values.yaml](values.yaml) describes every value.

## NetworkPolicy

incentru only connects out: it accepts no connections. With `networkPolicy.enabled`, the chart adds
a NetworkPolicy for its pods that:

- allows no incoming connections;
- allows outgoing connections to the cluster DNS (`networkPolicy.dns`: the `kube-dns` pods in
  `kube-system`, port 53 over UDP and TCP);
- allows outgoing connections to InCentru Cloud (`networkPolicy.cloud.cidrs` on
  `networkPolicy.cloud.ports`, 443 by default);
- allows outgoing connections to the addresses in `networkPolicy.allow` and the rules in
  `networkPolicy.extraEgress`;
- blocks everything else, other pods in the cluster included.

A NetworkPolicy matches addresses, not host names, so `networkPolicy.cloud.cidrs` must list the
addresses InCentru Cloud's host names resolve to: the enrolment API and the stream endpoint and, with
`selfUpdate`, the host the releases are downloaded from. The chart refuses to render the policy
without them. When those addresses change, update the values.

```yaml
networkPolicy:
  enabled: true
  cloud:
    cidrs: [192.0.2.10/32, 192.0.2.11/32]
  allow:
    # A PostgreSQL database
    - cidrs: [10.20.4.15/32]
      ports: [5432]
    # The LDAP servers, except one subnet
    - cidrs: [10.30.0.0/24]
      except: [10.30.0.128/25]
      ports: [{ port: 636, protocol: TCP }]
  extraEgress:
    # A node-local DNS cache
    - to:
        - ipBlock: { cidr: 169.254.20.10/32 }
      ports:
        - { port: 53, protocol: UDP }
        - { port: 53, protocol: TCP }
```

A port in `cloud.ports` or `allow[].ports` is a number (TCP) or a map with `port`, `protocol` and
`endPort`. An `allow` entry without ports allows every port on its addresses; an entry without
`cidrs` is refused, since it would allow every address. `except` applies to every CIDR of its entry
and Kubernetes rejects an `except` outside its CIDR, so give an entry with `except` one CIDR. If the cluster's DNS
pods carry other labels or run elsewhere (OpenShift, a node-local DNS cache), set
`networkPolicy.dns.namespaceSelector` and `networkPolicy.dns.podSelector`, or turn
`networkPolicy.dns.enabled` off and add the rule under `extraEgress`.

The policy is enforced only when the cluster's network plugin supports NetworkPolicy; with one that
does not, it has no effect.

The policy and the node's egress lock (`locks.egress`, see [docs/locks.md](../../../docs/locks.md))
both apply: the policy limits the addresses the pod can reach at the network, and the lock limits the
host names and addresses the node's actions connect to. A connection must pass both.
