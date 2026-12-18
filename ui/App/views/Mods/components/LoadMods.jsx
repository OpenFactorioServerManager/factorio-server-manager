import React, {useEffect, useState} from "react";
import savesResource from "../../../../api/resources/saves";
import Select from "../../../components/Select";
import Label from "../../../components/Label";
import {useForm} from "react-hook-form";
import Button from "../../../components/Button";
import modResource from "../../../../api/resources/mods";
import FactorioLogin from "./AddMod/components/FactorioLogin";
import ConfirmDialog from "../../../components/ConfirmDialog";
import {errorMessage} from "../../../../api/client";
import {trackProgress} from "../../../../progress";

const statusStyle = {
    installed: "text-green",
    skipped: "text-gray-500",
    failed: "text-red"
};

export const LoadModsResults = ({save, results}) => {
    const count = status => results.filter(r => r.status === status).length;

    return (
        <div className="mt-4" data-testid="load-mods-results">
            <p className="font-bold mb-2">
                Mods from save "{save}":
                {" "}{count("installed")} installed, {count("skipped")} skipped, {count("failed")} failed
            </p>
            <table className="w-full text-left">
                <thead>
                <tr>
                    <th className="pr-4">Mod</th>
                    <th className="pr-4">Version</th>
                    <th className="pr-4">Result</th>
                    <th>Details</th>
                </tr>
                </thead>
                <tbody>
                {results.map(r =>
                    <tr key={`${r.name}-${r.version}`}>
                        <td className="pr-4">{r.name}</td>
                        <td className="pr-4">{r.version}</td>
                        <td className={`pr-4 font-bold ${statusStyle[r.status] || ""}`}>{r.status}</td>
                        <td>{r.message}</td>
                    </tr>
                )}
                </tbody>
            </table>
        </div>
    );
}

const LoadMods = ({refreshMods}) => {

    const [saves, setSaves] = useState([]);
    const {register, reset, handleSubmit} = useForm();
    const [isLoading, setIsLoading] = useState(false);
    const [isDisabled, setIsDisabled] = useState(true);
    const [isFactorioAuthenticated, setIsFactorioAuthenticated] = useState(false);
    const [loadModsData, setLoadModsData] = useState(undefined);
    const [loadResult, setLoadResult] = useState(undefined);

    useEffect(() => {
        (async () => {
            setIsFactorioAuthenticated(await modResource.portal.status())

            const s = await savesResource.list()
            setSaves(s);
            if (s.length > 0) {
                setIsDisabled(false);
            }
            reset();
        })();
    }, []);

    const loadModsRequested = data => {
        setIsLoading(true);
        setLoadModsData(data);
    }

    const loadMods = data => trackProgress(`Loading mods from save ${data.save}`, loadModsFromSave(data));

    const loadModsFromSave = async data => {
        setLoadResult(undefined);
        try {
            // the global error flash already tells what went wrong, so failures just end the loading state
            await modResource.deleteAll();
            const {mods} = await savesResource.mods(data.save);
            const response = await modResource.portal.installMultiple(mods);

            const results = response?.results ?? [];
            setLoadResult({save: data.save, results});
            refreshMods();

            const failed = results.filter(r => r.status === "failed").length;
            if (failed > 0) {
                window.flash(`Loaded mods from save file ${data.save}, but ${failed} mod(s) could not be installed.`, "red");
            } else {
                window.flash(`Mods are loaded from save file ${data.save}.`, "green");
            }
        } catch (err) {
            // refresh anyway: delete-all may have succeeded before the failure
            refreshMods();
            setLoadResult({save: data.save, error: errorMessage(err, "Loading the mods failed")});
        } finally {
            setIsLoading(false);
            setLoadModsData(undefined);
        }
    }

    return isFactorioAuthenticated
        ? <form onSubmit={handleSubmit(loadModsRequested)}>
            <Label text="Save" htmlFor="save"/>
            <Select
                register={register('save')}
                className="mb-4"
                disabled={isDisabled}
                options={saves?.map(save => new Object({
                    name: save.name,
                    value: save.name
                }))}
            />
            <Button isSubmit={true} isDisabled={isDisabled} isLoading={isLoading}>Load</Button>
            <ConfirmDialog
                title="Load Mods from Save"
                content={`Loading the Mods from Save "${loadModsData?.save}" will remove all currently installed Mods.`}
                isOpen={loadModsData !== undefined}
                close={() => {
                    setIsLoading(false);
                    setLoadModsData(undefined);
                }}
                onSuccess={() => loadMods(loadModsData)}
            />
            {loadResult?.error &&
                <p className="mt-4 text-red font-bold" data-testid="load-mods-error">
                    Could not load the mods from save "{loadResult.save}": {loadResult.error}
                </p>
            }
            {loadResult?.results && <LoadModsResults save={loadResult.save} results={loadResult.results}/>}
        </form>
        : <FactorioLogin setIsFactorioAuthenticated={setIsFactorioAuthenticated}/>
}

export default LoadMods;
