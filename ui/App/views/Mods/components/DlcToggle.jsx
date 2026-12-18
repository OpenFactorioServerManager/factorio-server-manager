import React, {useEffect, useState} from "react";
import modsResource from "../../../../api/resources/mods";
import Panel from "../../../components/Panel";
import Button from "../../../components/Button";
import {useTranslation} from "react-i18next";

// Switches between vanilla and Space Age (space-age, quality and elevated-rails
// in mod-list.json). Not shown for Factorio versions without the DLC.
const DlcToggle = ({disabled = false, reloadKey}) => {
    const {t} = useTranslation();
    const [state, setState] = useState(null);
    const [isLoading, setIsLoading] = useState(false);

    useEffect(() => {
        modsResource.dlc.get().then(setState).catch(() => setState(null));
    }, [reloadKey]);

    if (state === null || !state.supported) {
        return null;
    }

    const change = spaceAge => {
        setIsLoading(true);
        modsResource.dlc.set(spaceAge)
            .then(setState)
            .catch(() => modsResource.dlc.get().then(setState).catch(() => undefined))
            .finally(() => setIsLoading(false));
    }

    return (
        <Panel
            title={t("mods.dlc.title")}
            className="mb-6"
            content={
                <div className="flex items-center" data-testid="dlc-toggle">
                    <span className="mr-4">
                        {t("mods.dlc.running")}: <strong data-testid="dlc-state">{state.space_age ? t("mods.dlc.space_age") : t("mods.dlc.vanilla")}</strong>
                        <span className="text-gray-500 ml-2 text-sm">
                            {state.space_age
                                ? t("mods.dlc.enabled_hint")
                                : t("mods.dlc.disabled_hint")}
                        </span>
                    </span>
                    <Button size="sm" isLoading={isLoading} isDisabled={disabled}
                            onClick={() => change(!state.space_age)}>
                        {state.space_age ? t("mods.dlc.switch_to_vanilla") : t("mods.dlc.switch_to_space_age")}
                    </Button>
                </div>
            }
        />
    );
}

export default DlcToggle;
