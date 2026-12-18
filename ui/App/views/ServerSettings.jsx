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

    const { t } = useTranslation();

    const [settings, setSettings] = useState();
    const [numberInputs, setNumberInputs] = useState([]);

    const {register: registerForm, handleSubmit, formState: {errors}, control} = useForm();

    // labels and help texts of the known settings; the keys have to be literals for the i18n check
    const labels = {
        admins: t("server_settings.admins"),
        name: t("server_settings.name"),
        description: t("server_settings.description"),
        tags: t("server_settings.tags"),
        max_players: t("server_settings.max_players"),
        visibility: t("server_settings.visibility"),
        username: t("server_settings.username"),
        password: t("server_settings.password"),
        token: t("server_settings.token"),
        game_password: t("server_settings.game_password"),
        require_user_verification: t("server_settings.require_user_verification"),
        max_upload_in_kilobytes_per_second: t("server_settings.max_upload_in_kilobytes_per_second"),
        max_upload_slots: t("server_settings.max_upload_slots"),
        minimum_latency_in_ticks: t("server_settings.minimum_latency_in_ticks"),
        max_heartbeats_per_second: t("server_settings.max_heartbeats_per_second"),
        ignore_player_limit_for_returning_players: t("server_settings.ignore_player_limit_for_returning_players"),
        allow_commands: t("server_settings.allow_commands"),
        autosave_interval: t("server_settings.autosave_interval"),
        autosave_slots: t("server_settings.autosave_slots"),
        afk_autokick_interval: t("server_settings.afk_autokick_interval"),
        auto_pause: t("server_settings.auto_pause"),
        auto_pause_when_players_connect: t("server_settings.auto_pause_when_players_connect"),
        only_admins_can_pause_the_game: t("server_settings.only_admins_can_pause_the_game"),
        autosave_only_on_server: t("server_settings.autosave_only_on_server"),
        non_blocking_saving: t("server_settings.non_blocking_saving"),
        minimum_segment_size: t("server_settings.minimum_segment_size"),
        minimum_segment_size_peer_count: t("server_settings.minimum_segment_size_peer_count"),
        maximum_segment_size: t("server_settings.maximum_segment_size"),
        maximum_segment_size_peer_count: t("server_settings.maximum_segment_size_peer_count"),
    };
    // the help text is shown when the settings file has a matching `_comment_<name>` entry
    const helps = {
        max_players: t("server_settings.max_players_help"),
        visibility: t("server_settings.visibility_help"),
        credentials: t("server_settings.credentials_help"),
        token: t("server_settings.token_help"),
        require_user_verification: t("server_settings.require_user_verification_help"),
        max_upload_in_kilobytes_per_second: t("server_settings.max_upload_in_kilobytes_per_second_help"),
        max_upload_slots: t("server_settings.max_upload_slots_help"),
        minimum_latency_in_ticks: t("server_settings.minimum_latency_in_ticks_help"),
        max_heartbeats_per_second: t("server_settings.max_heartbeats_per_second_help"),
        ignore_player_limit_for_returning_players: t("server_settings.ignore_player_limit_for_returning_players_help"),
        allow_commands: t("server_settings.allow_commands_help"),
        autosave_interval: t("server_settings.autosave_interval_help"),
        autosave_slots: t("server_settings.autosave_slots_help"),
        afk_autokick_interval: t("server_settings.afk_autokick_interval_help"),
        auto_pause: t("server_settings.auto_pause_help"),
        auto_pause_when_players_connect: t("server_settings.auto_pause_when_players_connect_help"),
        autosave_only_on_server: t("server_settings.autosave_only_on_server_help"),
        non_blocking_saving: t("server_settings.non_blocking_saving_help"),
        segment_sizes: t("server_settings.segment_sizes_help"),
    };
    const visibilityLabels = {
        public: t("server_settings.visibility_public"),
        lan: t("server_settings.visibility_lan"),
    };
    // a few comments in the settings file do not carry the name of the field they describe
    const commentNames = {
        username: ["username", "credentials"],
        minimum_segment_size: ["minimum_segment_size", "segment_sizes"],
    };
    const helpFor = key => {
        const name = (commentNames[key] || [key]).find(n => settings?.["_comment_" + n] != null);
        return name ? (helps[name] ?? settings["_comment_" + name]) : null;
    };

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
                                        <Checkbox checked={value[key]} register={registerForm(`visibility.${key}`)} text={visibilityLabels[key] || key}/>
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
                                return null;
                            }

                            const value = settings[key]
                            const label = labels[key] || key.replaceAll('_', ' ')
                            const comment = helpFor(key);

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
