import Axios from "axios";
import i18n from "../App/i18n";

const client = Axios.create({
    withCredentials: true,
    headers: {
        'Content-Type': 'application/json'
    }
});

// the message of an error response: the body is usually a plain string, but may be {message}
export const errorMessage = (err, fallback = i18n.t("common.request_failed")) => {
    const data = err?.response?.data;
    if (typeof data === "string" && data !== "") {
        return data;
    }
    if (typeof data?.message === "string" && data.message !== "") {
        return data.message;
    }
    return err?.message || fallback;
};

client.interceptors.response.use(res => res, err => {
    // requests can opt out of the global flash message with {skipErrorFlash: true}
    if (err.config?.skipErrorFlash) {
        return Promise.reject(err);
    }
    if (!err.response) {
        // network error, no response at all
        window.flash(errorMessage(err, i18n.t("common.network_error")), "red");
    } else if (err.response.status === 502) {
        window.flash(i18n.t("common.service_unavailable"), "red");
    } else if (err.response.status !== 401) {
        window.flash(errorMessage(err), "red");
    }
    return Promise.reject(err);
});

export default client;