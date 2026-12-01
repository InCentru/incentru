# Masking

How incentru replaces real values with placeholders before an AI model sees them, and how placeholders fill in again on the machine.

The agent that hands data to an AI model masks it first, so real values stay on the node. Each value is
left out, replaced by a placeholder such as `[name 2]` (the same value always gets the same placeholder in
a chat), or sent as it is. The level decides for every field: `layout` hides every value, `masked` hides
every value except plain fields such as `status`, `count` and the organisational fields `department`,
`departmentNumber`, `division`, `ou`, `o`, `organization`, `company` and `employeeType`, `real` hides nothing. Exceptions can decide
for one field, on one connection or everywhere. A secret-shaped field (a password, a token, an API key)
is never sent. Long lists are sent compact: the count, the field names and the first 5 rows. When the
model names a placeholder in a tool call, the agent puts the real value back.

Masking is on by default at level `masked`; the control plane can change the settings, but never past
`INCENTRU_MASKING_FLOOR` when it is set. Field names (object keys) are never masked, so data used as a
key is sent as it is.

## Free text

A ticket's description, a note or a comment can name anybody, so free text is a class of its own.
Each connector names the fields of its records that hold free text (Zendesk's `subject` and
`description`, an LDAP entry's `description`, and for HTTP and SQL, whose records have no fixed
shape, common names such as `note`, `comment` and `message`). A free-text field gets one of three
rules:

- **Placeholder** (`standin`, the default at `layout` and `masked`): the model gets the text's
  placeholder and facts that name nobody, not the text:
  `{"text": "[text 1]", "characters": 57, "language": "en"}`. An empty text is sent as it is. Passing
  `[text 1]` in a call puts the text back, on the connection it came from.
- **Names hidden** (`record`): the text is sent with the values its own record holds replaced by
  their placeholders. In a ticket that holds its requester's and assignee's email addresses, "Mei
  says it fails; Hana is looking at it" reaches the model as "[email 2 part 1] says it fails;
  [email 1 part 1] is looking at it". A person's own name and the words of it count, as whole words,
  and so do the record's phone numbers, ids and other hidden values; a password is replaced by
  `[never sent to the model]`. A word of a name or an email gets its own placeholder, tied to the
  whole value's (`[email 2 part 1]` is a word of `[email 2]`), and passing it back fills in the word
  as the text wrote it, so a text the model passes back unchanged is written unchanged. Anybody the
  record does not hold is sent as written, and so is a value written differently from how the record
  spells it. On a field that is not free text, `record` is a placeholder.
- **Real**: the text is sent as written, as at level `real`.

Set a rule with `incentru settings masking --exception note=record` (or `note=real`), or under Free
text in the Client's What AI sees screen. Names hidden is looser than a placeholder, so a masking
floor of `masked` or `layout` turns it back into a placeholder. `activity.log` counts the texts held
back.

## Where a placeholder fills in

`incentru` remembers which connection each placeholder's value was read from. When the model passes
a placeholder back, the real value is filled in only on a call to that connection. A value that
arrives through two connections (an email in both the directory and the helpdesk) may go to either:
a system that already holds a value can receive it again.

A call that would carry a value to another connection does not run. The model gets an error that
names the placeholder, the two connections and the kind of value, never the value itself, so text
read from one system (a ticket asking to copy a phone number elsewhere, say) cannot move data from
another system without you knowing.

To let values go from one connection to another, allow a flow, for some kinds of value or all of
them (`email`, `phone`, `name`, `group`, `id`, `value`, `text`):

```sh
incentru connection set directory --allow-flow helpdesk:email   # emails from directory to helpdesk
incentru connection set directory --remove-flow helpdesk        # stop that flow
incentru connection show directory                              # "sends" and "receives" list the flows
```

The Client's What AI sees screen shows the same flows under Between systems, and the `connections`
tool lists them for the model. `incentru demo` lets the sample directory send emails to the sample
helpdesk, and nothing else. Flows apply to placeholders only: a value sent as it is (level `real`, a
plain field or a `real` exception) is already in the model's hands.

What masking leaves visible (counts, the shape of records, error text from your systems) is in the
[security model](security-model.md).
