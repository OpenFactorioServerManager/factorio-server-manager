import React, {useState} from "react";
import {faChevronDown, faChevronRight, faSpinner, faTrashAlt, faUpload} from "@fortawesome/free-solid-svg-icons";
import {FontAwesomeIcon} from "@fortawesome/react-fontawesome";
import modsResource from "../../../../api/resources/mods";
import ModList from "./ModList";
import ConfirmDialog from "../../../components/ConfirmDialog";
import {trackProgress} from "../../../../progress";
import {useTranslation} from "react-i18next";

const ModPack = ({modPack, reloadModPacks, factorioVersion, reloadMods, disabled = false}) => {

    const {t} = useTranslation();

    const [isLoading, setIsLoading] = useState(false);
    const [isLoadModPackDialogOpen, setIsLoadModPackDialogOpen] = useState(false);
    // collapsed by default; remembered per mod pack in this browser
    const storageKey = `modpack-expanded:${modPack.name}`;
    const [isExpanded, setIsExpanded] = useState(() => {
        try {
            return window.localStorage.getItem(storageKey) === "1";
        } catch (e) {
            return false;
        }
    });

    const toggleExpanded = () => {
        const next = !isExpanded;
        setIsExpanded(next);
        try {
            window.localStorage.setItem(storageKey, next ? "1" : "0");
        } catch (e) {
            // storage unavailable: the state just is not remembered
        }
    }


    const deleteModPack = modName => {
        return modsResource.packs
            .delete(modName)
            .then(reloadModPacks)
    }

    const toggleMod = modName => {
        return modsResource
            .packs
            .mods
            .toggle(modPack.name, modName)
            .then(reloadModPacks)
    }

    const updateMod = version => {
        return modsResource
            .packs
            .mods
            .update(modPack.name, version)
            .then(reloadModPacks)
    }

    const deleteMod = modName => {
        return modsResource
            .packs
            .mods
            .delete(modPack.name, modName)
            .then(reloadModPacks)
    }

    const loadModPack = name => {
        setIsLoading(true)
        return trackProgress(t("mods.mod_pack.loading", {name}), modsResource.packs.load(name))
            .then(reloadMods)
            .finally(() => setIsLoading(false))
    }

    return (
        <div className="mb-4">
            <div className="flex items-center justify-between">
                <h2 className="text-lg text-dirty-white mb-1 inline cursor-pointer select-none"
                    data-testid="modpack-toggle"
                    aria-expanded={isExpanded}
                    onClick={toggleExpanded}>
                    <FontAwesomeIcon className="mr-2" icon={isExpanded ? faChevronDown : faChevronRight}/>
                    {modPack.name}
                    <span className="text-sm text-gray-light ml-2">({t("mods.mod_pack.mods_count", {count: modPack.mods?.mods?.length ?? 0})})</span>
                </h2>
                <div className="flex space-x-2">
                    {
                        !disabled &&
                        <>
                            <FontAwesomeIcon className="text-blue cursor-pointer hover:text-blue-light inline"
                                             onClick={() => setIsLoadModPackDialogOpen(true)}
                                             spin={isLoading}
                                             icon={isLoading ? faSpinner : faUpload}
                            />
                            <ConfirmDialog
                                title={t("mods.mod_pack.load_modpack")}
                                content={t("mods.mod_pack.load_confirm_dialog", {name: modPack.name})}
                                isOpen={isLoadModPackDialogOpen}
                                close={() => setIsLoadModPackDialogOpen(false)}
                                onSuccess={() => loadModPack(modPack.name)}
                            />
                        </>
                    }

                    <FontAwesomeIcon className="text-red cursor-pointer hover:text-red-light inline"
                                     onClick={() => deleteModPack(modPack.name)} icon={faTrashAlt}/>
                </div>
            </div>
            {isExpanded &&
                <ModList mods={modPack.mods?.mods ?? []}
                         factorioVersion={factorioVersion}
                         toggleMod={toggleMod}
                         updateMod={updateMod}
                         deleteMod={deleteMod}
                />
            }
        </div>
    )
}

export default ModPack;