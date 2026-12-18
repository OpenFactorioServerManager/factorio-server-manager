import React, {useState} from "react";
import Button from "../../../components/Button";
import Label from "../../../components/Label";
import modsResource from "../../../../api/resources/mods";
import {errorMessage} from "../../../../api/client";
import {trackProgress} from "../../../../progress";

const UploadMod = ({refetchInstalledMods}) => {

    const defaultFileName = 'Select Files ...'
    const [fileName, setFileName] = useState(defaultFileName);
    // the selected files are kept here (not in react-hook-form): the form value would
    // not follow the custom onChange below
    const [selectedFiles, setSelectedFiles] = useState([]);
    const [isUploading, setIsUploading] = useState(false);
    const [results, setResults] = useState(undefined);

    const onSubmit = e => {
        e.preventDefault();
        const form = e.target;
        const files = selectedFiles;
        if (files.length === 0) {
            return;
        }
        setIsUploading(true)
        setResults(undefined);
        const label = files.length === 1 ? `Uploading ${files[0].name}` : `Uploading ${files.length} files`;
        trackProgress(label, modsResource.upload(files))
            .then(response => {
                setResults(response?.results ?? []);
                const failed = (response?.results ?? []).filter(r => !r.success).length;
                if (failed > 0) {
                    window.flash(`${failed} of ${files.length} file(s) could not be uploaded.`, "red");
                }
                refetchInstalledMods();
            })
            .catch(err => {
                // a single failing file is answered with its own error status
                if (files.length > 1) {
                    setResults(files.map(f => ({file_name: f.name, success: false, error: errorMessage(err)})));
                }
            })
            .finally(() => {
                form.reset()
                setSelectedFiles([]);
                setFileName(defaultFileName)
                setIsUploading(false);
            })
    }

    const onFilesChanged = e => {
        const files = Array.from(e.currentTarget.files);
        setSelectedFiles(files);
        setFileName(files.length === 0 ? defaultFileName : files.map(f => f.name).join(", "));
    }

    return (
        <form onSubmit={onSubmit}>
            <Label text="Mods" htmlFor="mod_file"/>
            <div className="relative bg-white shadow text-black h-full w-full mb-4">
                <input
                    className="absolute left-0 top-0 opacity-0 cursor-pointer w-full h-full"
                    onChange={onFilesChanged}
                    id="mod_file"
                    type="file"
                    multiple
                    accept="application/zip,.zip,.dat,.json"
                />
                <div className="px-2 py-2">{fileName}</div>
            </div>
            <Button isLoading={isUploading} isSubmit={true}>Upload</Button>
            {results && results.length > 0 &&
                <table className="mt-4 w-full text-left" data-testid="upload-results">
                    <thead>
                    <tr>
                        <th className="pr-4">File</th>
                        <th className="pr-4">Result</th>
                        <th>Details</th>
                    </tr>
                    </thead>
                    <tbody>
                    {results.map((r, i) =>
                        <tr key={`${i}-${r.file_name}`}>
                            <td className="pr-4">{r.file_name}</td>
                            <td className={`pr-4 font-bold ${r.success ? "text-green" : "text-red"}`}>
                                {r.success ? "uploaded" : "failed"}
                            </td>
                            <td>{r.error}</td>
                        </tr>
                    )}
                    </tbody>
                </table>
            }
        </form>
    )
}

export default UploadMod;
