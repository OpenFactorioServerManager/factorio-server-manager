import React, {useState} from "react";
import Button from "../../../components/Button";
import Label from "../../../components/Label";
import modsResource from "../../../../api/resources/mods";
import {errorMessage} from "../../../../api/client";
import {trackProgress} from "../../../../progress";
import {useTranslation} from "react-i18next";

const UploadMod = ({refetchInstalledMods}) => {

    const {t} = useTranslation();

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
        const label = files.length === 1 ? t("mods.upload_results.uploading_file", {name: files[0].name}) : t("mods.upload_results.uploading_files", {count: files.length});
        trackProgress(label, modsResource.upload(files))
            .then(response => {
                setResults(response?.results ?? []);
                const failed = (response?.results ?? []).filter(r => !r.success).length;
                if (failed > 0) {
                    window.flash(t("mods.upload_results.flash_failed", {failed, total: files.length}), "red");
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
                setIsUploading(false);
            })
    }

    const onFilesChanged = e => {
        const files = Array.from(e.currentTarget.files);
        setSelectedFiles(files);
    }

    return (
        <form onSubmit={onSubmit}>
            <Label text={t("mods.title")} htmlFor="mod_file"/>
            <div className="relative bg-white shadow text-black h-full w-full mb-4">
                <input
                    className="absolute left-0 top-0 opacity-0 cursor-pointer w-full h-full"
                    onChange={onFilesChanged}
                    id="mod_file"
                    type="file"
                    multiple
                    accept="application/zip,.zip,.dat,.json"
                />
                <div className="px-2 py-2">{selectedFiles.length === 0 ? t("mods.select_files") : selectedFiles.map(f => f.name).join(", ")}</div>
            </div>
            <Button isLoading={isUploading} isSubmit={true}>{t("upload")}</Button>
            {results && results.length > 0 &&
                <table className="mt-4 w-full text-left" data-testid="upload-results">
                    <thead>
                    <tr>
                        <th className="pr-4">{t("mods.upload_results.file")}</th>
                        <th className="pr-4">{t("mods.upload_results.result")}</th>
                        <th>{t("mods.upload_results.details")}</th>
                    </tr>
                    </thead>
                    <tbody>
                    {results.map((r, i) =>
                        <tr key={`${i}-${r.file_name}`}>
                            <td className="pr-4">{r.file_name}</td>
                            <td className={`pr-4 font-bold ${r.success ? "text-green" : "text-red"}`}>
                                {r.success ? t("mods.upload_results.uploaded") : t("mods.upload_results.failed")}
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
