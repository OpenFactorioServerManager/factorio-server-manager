import React, {useEffect, useState} from "react";
import Modal from "../../../components/Modal";
import Button from "../../../components/Button";
import savesResource from "../../../../api/resources/saves";

const suggestName = name => {
    const base = name.replace(/\.zip$/i, "");
    return `${base}-copy`;
}

// Asks for a name and copies the save (e.g. an autosave) to it
const CopySaveDialog = ({save, close, onSuccess}) => {
    const [name, setName] = useState("");
    const [isLoading, setIsLoading] = useState(false);

    useEffect(() => {
        setName(save ? suggestName(save.name) : "");
    }, [save]);

    const copy = () => {
        setIsLoading(true);
        savesResource.copy(save.name, name.trim())
            .then(message => {
                window.flash(message, "green");
                onSuccess();
                close();
            })
            .catch(() => undefined) // the global error flash tells what went wrong
            .finally(() => setIsLoading(false));
    }

    return (
        <Modal
            isOpen={!!save}
            title="Copy Save"
            content={
                <form onSubmit={e => {
                    e.preventDefault();
                    if (name.trim() !== "" && !isLoading) {
                        copy();
                    }
                }}>
                    <p className="mb-2">Copy "{save?.name}" to a new save:</p>
                    <input
                        className="shadow appearance-none border w-full py-2 px-3 text-black"
                        data-testid="copy-save-name"
                        value={name}
                        onChange={e => setName(e.target.value)}
                        autoFocus
                    />
                </form>
            }
            actions={
                <>
                    <Button size="sm" type="danger" className="mr-2" onClick={close}>Cancel</Button>
                    <Button size="sm" type="success" isLoading={isLoading} isDisabled={name.trim() === ""}
                            onClick={copy}>Copy</Button>
                </>
            }
        />
    );
}

export default CopySaveDialog;
