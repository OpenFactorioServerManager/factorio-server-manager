import i18n from "i18next";
import {initReactI18next} from "react-i18next";
import LanguageDetector from "i18next-browser-languagedetector";
import enTranslations from "./locales/en.json";
import ruTranslations from "./locales/ru.json";

// To add a language: create ui/App/locales/<code>.json with the same keys as
// en.json and add it here. `npm run test:i18n` checks that no key is missing.
export const languages = [
    {code: "en", name: "English", translation: enTranslations},
    {code: "ru", name: "Русский", translation: ruTranslations},
];

const resources = Object.fromEntries(
    languages.map(({code, translation}) => [code, {translation}])
);

i18n
    .use(LanguageDetector)
    .use(initReactI18next)
    .init({
        resources,
        supportedLngs: languages.map(l => l.code),
        // "ru-RU" -> "ru"
        nonExplicitSupportedLngs: true,
        load: "languageOnly",
        fallbackLng: "en",
        detection: {
            convertDetectedLanguage: (lng) => lng.split("-")[0],
            // the choice is saved in localStorage (key "i18nextLng")
            order: ["localStorage", "navigator"],
            caches: ["localStorage"],
        },
        interpolation: {
            escapeValue: false, // React already escapes
        },
    });

const applyDocumentLanguage = (lng) => {
    document.documentElement.lang = (lng || "en").split("-")[0];
};
applyDocumentLanguage(i18n.language);
i18n.on("languageChanged", applyDocumentLanguage);

export default i18n;
