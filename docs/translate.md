# Translating the Client

The Client's text is written in English, and the English text is also the key to its
translation. A language is one file, `internal/i18n/<code>.json`, that maps each English text to
the same text in that language. English needs no file.

## Add a language

1. Copy `internal/i18n/ro.json` to `internal/i18n/<code>.json`, where `<code>` is the language's
   two-letter code (`de`, `fr`, `pt`), and translate every value. Keep the keys in English.
2. Add the code to `Supported` in `internal/i18n/i18n.go`, and its plural rule to `Form` there if
   it is not like English (one thing, or any other number).
3. Add the language, written in itself, to `NAMES` in `internal/client/ui/src/lib/i18n.ts` and to the small
   table in `internal/client/web/signed-in.js`.
4. Check that the Client's fonts cover its letters. The fonts hold the Latin and extended Latin
   letters; another script needs its font files in `internal/client/web/fonts` and an
   `@font-face` rule in `internal/client/ui/src/app.css`.
5. Build the Client, as [Changing the Client](../CONTRIBUTING.md#changing-the-client) describes, when
   you changed a file in `internal/client/ui`.
6. Run `go test ./internal/client/ ./internal/i18n/`. The tests fail on a text that has no
   translation yet, on a translation whose English text is no longer used, and on a translation
   whose placeholders differ from the English.

## How a text looks

- `{name}` is filled in by the Client: a person's name, a system, a number. Keep every
  placeholder, in the place your language needs it.
- `%s`, `%d` and `%q` are the same, in texts that come from the Go code. If your language needs
  them in another order, number them: `%[2]s … %[1]s`.
- A text about a number of things can have one translation per plural form:

  ```json
  "{n} systems are set up": {"one": "{n} sistem este configurat", "few": "{n} sisteme sunt configurate", "other": "{n} de sisteme sunt configurate"}
  ```

  The key is the English text for many things. The forms are `one`, `few` and `other`, as `Form`
  in `internal/i18n/i18n.go` chooses them; a language with fewer forms repeats one of them.

## Words

Write for someone who has never opened a terminal: short sentences, the words people use every
day, and "you" as a friend would say it. Keep `incentru`, `InCentru Cloud` and the names of AI
tools and systems as they are. Use the same word for the same thing on every screen; the Romanian
file is a good place to see which words the Client uses.

## Writing new text in the Client

- In the Client's sources (`internal/client/ui/src`), wrap every text a person reads in `t("…")`:
  `<h2>{t("Your systems")}</h2>`, `placeholder={t("…")}`. A text about a number of things goes in
  `tn(n, "{n} thing", "{n} things")`, and a sentence with a link or bold word inside in
  `<Rich parts={tx("Open {page} to …", { page })} />`, where `page` is a snippet. Write the English in
  double quotes; the tests find it that way, and fail on a text that is not wrapped.
- Never build a sentence from pieces. One whole sentence is one text, so a translation can put
  its words in its own order.
- In Go, text the Client shows goes through `client.Problemf`, or `i18n.Tc(ctx, …)` with the
  request's context.

## Integrations

An integration carries its own translations, in its `connector.json`, including the words its
previews show. See [Translations](connector-language.md#translations).
