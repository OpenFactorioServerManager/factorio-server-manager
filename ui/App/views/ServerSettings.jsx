import Panel from "../components/Panel";
import React, {useEffect, useState} from "react";
import settingsResource from "../../api/resources/settings";
import Input from "../components/Input";
import Textarea from "../components/Textarea";
import Label from "../components/Label";
import Checkbox from "../components/Checkbox";
import InputPassword from "../components/InputPassword";
import Button from "../components/Button";
import {useForm} from "react-hook-form";
import { useTranslation } from "react-i18next";

const ServerSettings = () => {

    const { t, i18n } = useTranslation();

    const [settings, setSettings] = useState();
    const [numberInputs, setNumberInputs] = useState([]);

    const {register: registerForm, handleSubmit, formState: {errors}, control} = useForm();

    const fetchSettings = async () => {
        const res = await settingsResource.server.list();
        setSettings(res);
    };

    const saveServerSettings = data => {
        data.tags = data.tags.split(',');
        data.admins = data.admins.split(',');

        numberInputs.forEach(numberInput => {
            data[numberInput] = parseInt(data[numberInput]);
        });

        Object.keys(settings).map(key => {
            if (key.startsWith("_comment")) {
                data[key] = settings[key];
            }
        });
       settingsResource.server.update(data)
           .then(() => {
               fetchSettings()
                   .then(() => window.flash(t("saved"), "green"))
           });
    }

    useEffect(() => {
        fetchSettings();
    }, []);

    const formTypeField = (name, value, label = null) => {
        if (name.startsWith("_comment_")) {
            return null;
        }

        const register = registerForm(name);

        switch (typeof value) {
            case "undefined":
                break;
            case "function":
                break;
            case "symbol":
                break;
            case "bigint":
                break;
            case "number":

                if(numberInputs.indexOf(name) === -1) {
                    setNumberInputs(old => [...old, name])
                }

                return (
                    <>
                        <Label htmlFor={name} text={label}/>
                        <Input type="number" register={register} defaultValue={value} />
                    </>
                )
            case "string":
                if (name.includes("password")) {
                    return (
                        <>
                            <Label htmlFor={name} text={label}/>
                            <InputPassword name={name} register={register} defaultValue={value}/>
                        </>
                    )
                } else if (name === "description") {
                    return (
                        <>
                            <Label htmlFor={name} text={label}/>
                            <Textarea register={register} defaultValue={value}/>
                        </>
                    )
                } else {
                    return (
                        <>
                            <Label htmlFor={name} text={label}/>
                            <Input name={name} register={register} defaultValue={value}/>
                        </>
                    )
                }
            case "boolean":
                return (
                    <Checkbox checked={value} text={label} register={register} name={name}/>
                )
            case "object":
                if (Array.isArray(value)) {
                    return (
                        <>
                            <Label htmlFor={name} text={label}/>
                            <Input name={name} register={register} defaultValue={value}/>
                        </>
                    )
                } else if (name.includes("visibility")) {
                    return (
                        <>
                            <Label text={t("server_settings.visibility")}/>
                            <div className="flex">
                                {Object.keys(value).map(key => (
                                    <div className="mr-4" key={`visibility-${key}`}>
                                        <Checkbox checked={value[key]} register={registerForm(`visibility.${key}`)} text={key}/>
                                    </div>
                                ))}
                            </div>
                        </>
                    )
                }
                break;
            default:
                return (
                    <>
                        <Label htmlFor={name} text={label}/>
                        <Input name={name} register={register} defaultValue={value}/>
                    </>
                )
        }
    }

    return (
        <form className="mb-4" onSubmit={handleSubmit(saveServerSettings)}>
            <Panel
                title={t("server_settings.title")}
                content={
                    <>
                        {settings && Object.keys(settings).map(key => {
                            if (key.startsWith("_comment_")) {
                                return (
                                    <div key={key}>
                                        {formTypeField(key, value)}
                                    </div>
                                );
                            }


                            const value = settings[key]
                            const label = t("server_settings." + key)
                            const comment = settings["_comment_" + key] != null ? t("server_settings._comment_" + key) : null;

                            return (
                                <div className="mb-4" key={`wrapper-${key}`}>
                                    {formTypeField(key, value, label)}
                                    <p className="text-sm italic">{comment}</p>
                                </div>
                            )
                        })}
                    </>
                }
                actions={
                    <Button isSubmit={true} type="success">{t('save')}</Button>
                }
            />
        </form>
    )
}

export default ServerSettings;
