import {useForm} from "react-hook-form";
import Button from "../../../components/Button";
import React, {useState} from "react";
import saves from "../../../../api/resources/saves";
import Label from "../../../components/Label";
import Input from "../../../components/Input";
import Error from "../../../components/Error";
import {useTranslation} from "react-i18next";

const CreateSaveForm = ({onSuccess, serverRunning}) => {
    const {t} = useTranslation();
    const {register, handleSubmit, formState: {errors}} = useForm();
    const [isLoading, setIsLoading] = useState(false);

    const onSubmit = async (data, e) => {
        setIsLoading(true);
        // a running game cannot create a new map, but it can save itself under a new name
        const request = serverRunning ? saves.serverSave(data.savefile) : saves.create(data.savefile);
        request
            .then(() => {
                e.target.reset();
                onSuccess();
            })
            .finally(() => setIsLoading(false))
    };

    return (
        <form onSubmit={handleSubmit(onSubmit)}>
            {serverRunning &&
                <p className="mb-4">{t("saves.save_running_info")}</p>
            }
            <div className="mb-6">
                <Label text={t("saves.save_form.file_name")} htmlFor="savefile"/>
                <Input register={register('savefile', {required: true})}/>
                <Error error={errors.savefile} message={t("saves.save_form.save_file_error_message")}/>
            </div>
            <Button type="success" isLoading={isLoading} isSubmit={true}>{serverRunning ? t("saves.save_game") : t("saves.save_form.create_save")}</Button>
        </form>
    )
}

export default CreateSaveForm;
