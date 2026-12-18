# Translations

The web UI is translated with [i18next](https://www.i18next.com/). The language is picked from the browser on the first
visit and can be changed with the *Language* button in the sidebar (or on the login page); the choice is stored in
the browser (`localStorage`). Shipped languages: English (`en`), Russian (`ru`).

## Adding a language

1. Copy `ui/App/locales/en.json` to `ui/App/locales/<code>.json` (e.g. `de.json`).
2. Translate the values. Keep the keys and the `{{placeholders}}` (like `{{name}}`) unchanged. Text you have not
   translated yet should keep the English text so nothing is shown empty.
3. Register the file in `ui/App/i18n.js` (import it and add an entry `{code, name, translation}` to the `languages` array).
4. Run the key check:
   ```
   npm run test:i18n      # also part of npm test and CI
   ```
5. Build (`npm run build`) and check the page visually.

## The key check

`scripts/check-i18n.js` fails when

* a language file is missing a key of `en.json`, or has an extra or empty key,
* the source uses a translation key that does not exist in `en.json`.

Add new UI text to `en.json` first, then to the other languages.
