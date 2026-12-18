import client from "../client";

export default {
    list: async (latest) => {
        const response = await client.get('/api/saves/list', {
            params: {
                latest
            }
        });
        return response.data;
    },
    delete: async (save) => {
        const response = await client.get(`/api/saves/rm/${save.name}`);
        return response.data;
    },
    copy: async (source, target) => {
        const response = await client.post('/api/saves/copy', {source, target});
        return response.data;
    },
    create: async (name) => {
        const response = await client.get(`/api/saves/create/${name}`);
        return response.data;
    },
    serverSave: async (name) => {
        const response = await client.post(`/api/saves/server-save/${encodeURIComponent(name)}`);
        return response.data;
    },
    upload: async file => {
        let formData = new FormData();
        formData.append("savefile", file);

        const response = await client.post(`/api/saves/upload`, formData, {
            headers: {
                "Content-Type": "multipart/form-data"
            }
        });
        return response.data;
    },
    mods: async save => {
        const response = await client.post("/api/saves/mods", {
            saveFile: save
        });
        return response.data;
    }
}