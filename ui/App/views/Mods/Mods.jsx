import Panel from "../../components/Panel";
import React, {useEffect, useState} from "react";
import modsResource from "../../../api/resources/mods";
import Button from "../../components/Button";
import server from "../../../api/resources/server";
import TabControl from "../../components/Tabs/TabControl";
import Tab from "../../components/Tabs/Tab";
import AddMod from "./components/AddMod/AddMod";
import UploadMod from "./components/UploadMod";
import LoadMods from "./components/LoadMods";
import Fuse from "fuse.js";
import CreateModPack from "./components/CreateModPack";
import ModPack from "./components/ModPack";
import ModList from "./components/ModList";
import DlcToggle from "./components/DlcToggle";
import {trackProgress} from "../../../progress";
import {useTranslation} from "react-i18next";

const Mods = ({serverStatus}) => {

    const {t} = useTranslation();

    const [installedMods, setInstalledMods] = useState([]);
    const [modPacks, setModPacks] = useState([])
    const [factorioVersion, setFactorioVersion] = useState(null);
    const [fuse, setFuse] = useState(undefined);
    const [isDeletingAllMods, setIsDeletingAllMods] = useState(false);
    const [isUpdatingAllMods, setIsUpdatingAllMods] = useState(false);
    const [updatableMods, setUpdatableMods] = useState([]);
    // bumped whenever mods are (re)loaded, so the DLC state is refetched
    const [dlcReloadKey, setDlcReloadKey] = useState(0);

    const addUpdatableMod = mod => {
        setUpdatableMods(mods => [...mods, mod])
    };

    const fetchInstalledMods = () => {
        setDlcReloadKey(key => key + 1);
        modsResource.installed()
            .then(setInstalledMods);
    };

    const fetchModPacks = () => {
        modsResource.packs.list()
            .then(setModPacks)
    }

    const deleteAllMods = () => {
        setIsDeletingAllMods(true);
        modsResource.deleteAll()
            .then(fetchInstalledMods)
            .finally(() => setIsDeletingAllMods(false))
    }

    const updateAllMods = () => {
        setIsUpdatingAllMods(true);

        // the server updates them one after another, so mod-list.json stays consistent
        trackProgress(t("mods.updating_all", {count: updatableMods.length}), modsResource.updateAll(updatableMods))
            .then(results => {
                const failed = results.filter(result => !result.success);
                if (failed.length > 0) {
                    window.flash(t("mods.update_failed", {list: failed.map(f => `${f.modName} (${f.error})`).join(", ")}), "red");
                }
            })
            .catch(() => window.flash(t("mods.update_all_failed"), "red"))
            .finally(() => {
                fetchInstalledMods();
                setIsUpdatingAllMods(false);
            });
    }

    useEffect(() => {
        server.factorioVersion()
            .then(data => {
                setFactorioVersion(data.base_mod_version)
                fetchInstalledMods();
                fetchModPacks();
            })

        // fetch list of mods
        modsResource.portal.list()
            .then(res => {
                setFuse(new Fuse(res.results, {
                    keys: [
                        {
                            "name": "name",
                            weight: 2
                        },
                        {
                            "name": "title",
                            weight: 1
                        }
                    ],
                    minMatchCharLength: 3
                }));
            });

    }, []);

    const toggleMod = modName => {
        return modsResource
            .toggle(modName)
            .then(fetchInstalledMods)
    }

    const deleteMod = modName => {
        return modsResource
            .delete(modName)
            .then(fetchInstalledMods)
    }

    const updateMod = version => {
        return trackProgress(t("mods.updating_mod", {name: version.modName}), modsResource.update(version))
            .then(fetchInstalledMods)
    }

    let disabled = serverStatus.running

    return (
        <div>
            {disabled ?
                <Panel className="mb-6"
                       content={
                           <div className="text-red font-bold text-xl">
                               {t("mods.change_mods_while_running_error_message")}
                           </div>
                       }
                />
                :
                <TabControl>
                    <Tab title={t("mods.install_mod")}>
                        <AddMod refetchInstalledMods={fetchInstalledMods} fuse={fuse}/>
                    </Tab>
                    <Tab title={t("mods.upload_mod")}>
                        <UploadMod refetchInstalledMods={fetchInstalledMods}/>
                    </Tab>
                    <Tab title={t("mods.load_mods")}>
                        <LoadMods refreshMods={fetchInstalledMods}/>
                    </Tab>
                </TabControl>
            }
            <DlcToggle disabled={disabled} reloadKey={dlcReloadKey}/>
            <Panel
                title={t("mods.title")}
                className="mb-6"
                content={
                    <ModList addUpdatableMod={addUpdatableMod}
                             toggleMod={toggleMod}
                             updateMod={updateMod}
                             deleteMod={deleteMod}
                             mods={installedMods}
                             factorioVersion={factorioVersion}
                             disabled={disabled}
                    />
                }
                actions={
                    <>
                        {
                            // `a && b` would only render b, so wrap both buttons
                            !disabled &&
                            <>
                                <Button size="sm" className="mr-2" type="danger" isLoading={isDeletingAllMods}
                                        onClick={deleteAllMods}>{t("mods.delete_all")}</Button>
                                <Button size="sm" className="mr-2" isLoading={isUpdatingAllMods}
                                        onClick={updateAllMods}>{t("mods.update_all")}</Button>
                            </>
                        }
                        <a className="bg-gray-light py-1 px-2 hover:glow-orange hover:bg-orange inline-block accentuated text-black font-bold"
                           href={modsResource.downloadAllURL}>{t("mods.download_all")}</a>
                    </>
                }
            />

            <Panel
                title={t("mods.mod_packs")}
                className="mb-6"
                content={
                    modPacks.map(
                        (pack, i) =>
                            <ModPack factorioVersion={factorioVersion}
                                     key={i}
                                     modPack={pack}
                                     reloadMods={fetchInstalledMods}
                                     reloadModPacks={fetchModPacks}
                                     disabled={disabled}
                            />
                    )
                }
                actions={
                    <CreateModPack onSuccess={fetchModPacks}/>
                }
            />
        </div>
    )
}

export default Mods;
