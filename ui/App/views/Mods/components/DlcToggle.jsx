import React, {useEffect, useState} from "react";
import modsResource from "../../../../api/resources/mods";
import Panel from "../../../components/Panel";
import Button from "../../../components/Button";

// Switches between vanilla and Space Age (space-age, quality and elevated-rails
// in mod-list.json). Not shown for Factorio versions without the DLC.
const DlcToggle = ({disabled = false, reloadKey}) => {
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
            title="Game content"
            className="mb-6"
            content={
                <div className="flex items-center" data-testid="dlc-toggle">
                    <span className="mr-4">
                        Running: <strong data-testid="dlc-state">{state.space_age ? "Space Age" : "Vanilla"}</strong>
                        <span className="text-gray-500 ml-2 text-sm">
                            {state.space_age
                                ? "space-age, quality and elevated-rails are enabled"
                                : "space-age, quality and elevated-rails are disabled"}
                        </span>
                    </span>
                    <Button size="sm" isLoading={isLoading} isDisabled={disabled}
                            onClick={() => change(!state.space_age)}>
                        {state.space_age ? "Switch to Vanilla" : "Switch to Space Age"}
                    </Button>
                </div>
            }
        />
    );
}

export default DlcToggle;
