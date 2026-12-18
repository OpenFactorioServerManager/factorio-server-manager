import React, {useEffect, useState} from "react";
import savesResource from "../../../api/resources/saves";
import Panel from "../../components/Panel";
import CreateSaveForm from "./components/CreateSaveForm";
import UploadSaveForm from "./components/UploadSaveForm";
import {FontAwesomeIcon} from "@fortawesome/react-fontawesome";
import CopySaveDialog from "./components/CopySaveDialog";
import {useTranslation} from "react-i18next";
import {faCopy, faDownload, faTrashAlt} from "@fortawesome/free-solid-svg-icons";

const Saves = ({serverStatus}) => {

    const {t} = useTranslation();
    const [saves, setSaves] = useState([]);
    const [saveToCopy, setSaveToCopy] = useState(null);

    const updateList = () => {
        savesResource.list()
            .then(res => {
                if (res) {
                    setSaves(res);
                }
            })

    }

    useEffect(() => {
        updateList()
    }, []);

    const deleteSave = async (save) => {
        const res = await savesResource.delete(save);
        if (res) {
            updateList()
        }
    }

    return (
        <>
            <div className="lg:flex mb-6">
                <Panel
                    title={serverStatus.running ? t("saves.save_running_game") : t("saves.create_save")}
                    className="lg:w-1/2 lg:mr-3 mb-6 lg:mb-0"
                    content={<CreateSaveForm onSuccess={updateList} serverRunning={serverStatus.running}/>}
                />
                <Panel
                    title={t("saves.upload_save")}
                    className="lg:w-1/2 lg:ml-3"
                    content={<UploadSaveForm onSuccess={updateList}/>}
                />
            </div>

            <Panel
                className="mb-4"
                title={t("saves.title")}
                content={
                    <div className="overflow-x-auto w-full">
                        <table className="w-full">
                            <thead>
                            <tr className="text-left py-1">
                                <th>{t("name")}</th>
                                <th>{t("saves.last_modified_newest_first")}</th>
                                <th>{t("saves.size")}</th>
                                <th>{t("actions")}</th>
                            </tr>
                            </thead>
                            <tbody>
                            {saves.map(save =>
                                <tr className="py-2 md:py-1" key={save.name}>
                                    <td className="pr-4">{save.name}</td>
                                    <td className="pr-4">{(new Date(save.last_mod)).toLocaleString()}</td>
                                    <td className="pr-4">{t("saves.size_mb", {size: parseFloat(save.size / 1024 / 1024).toFixed(3)})}</td>
                                    <td>
                                        <a href={`/api/saves/dl/${save.name}`} className="mr-2">
                                            <FontAwesomeIcon
                                                className="text-gray-light cursor-pointer hover:text-orange"
                                                icon={faDownload}/>
                                        </a>
                                        <FontAwesomeIcon
                                            title={t("saves.copy")}
                                            className="text-gray-light cursor-pointer hover:text-orange mr-2"
                                            onClick={() => setSaveToCopy(save)} icon={faCopy}/>
                                        <FontAwesomeIcon className="text-red cursor-pointer hover:text-red-light mr-2"
                                                         onClick={() => deleteSave(save)} icon={faTrashAlt}/>
                                    </td>
                                </tr>
                            )}
                            </tbody>
                        </table>
                    </div>
                }
            />
            <CopySaveDialog save={saveToCopy} close={() => setSaveToCopy(null)} onSuccess={updateList}/>
        </>
    )
}

export default Saves;
