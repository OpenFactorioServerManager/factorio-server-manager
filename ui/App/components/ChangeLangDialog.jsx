import React from 'react';
import Modal from "./Modal";
import Button from "./Button";
import {useTranslation} from "react-i18next";
import {languages} from "../i18n";

function ChangeLangDialog({isOpen, close}) {

    const {t, i18n} = useTranslation();
    const current = (i18n.resolvedLanguage || i18n.language || "en").split("-")[0];

    const changeLang = (code) => {
        i18n.changeLanguage(code);
        close();
    };

    return (
        <Modal
            title={t("lang")}
            content={
                <>
                    {languages.map(({code, name}) => (
                        <Button
                            key={code}
                            className="w-full mb-1"
                            onClick={() => changeLang(code)}
                        >{code === current ? "✓ " : ""}{name}</Button>
                    ))}
                </>
            }
            actions={
                <Button size="sm" type="danger" className="mr-2" onClick={close}>{t("cancel")}</Button>
            }
            isOpen={isOpen}
        />
    );
}

export default ChangeLangDialog;
