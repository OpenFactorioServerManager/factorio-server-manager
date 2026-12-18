import React, {useCallback, useEffect, useState} from 'react';
import {Trans, useTranslation} from "react-i18next";

import user from "../api/resources/user";
import Login from "./views/Login";
import {Navigate, Route, Routes} from "react-router";
import Controls from "./views/Controls";
import {BrowserRouter, Outlet} from "react-router-dom";
import Logs from "./views/Logs";
import Saves from "./views/Saves/Saves";
import Layout from "./components/Layout";
import server from "../api/resources/server";
import Mods from "./views/Mods/Mods";
import UserManagement from "./views/UserManagement/UserManagment";
import ServerSettings from "./views/ServerSettings";
import GameSettings from "./views/GameSettings";
import Console from "./views/Console";
import Help from "./views/Help";
import socket from "../api/socket";
import Panel from "./components/Panel";
import {Flash} from "./components/Flash";
import ProgressIndicator from "./components/ProgressIndicator";


const App = () => {

    const {t} = useTranslation();

    const [isAuthenticated, setIsAuthenticated] = useState(false);
    const [serverStatus, setServerStatus] = useState(null);
    const [currentUser, setCurrentUser] = useState(null);
    const [authMode, setAuthMode] = useState("local");
    const [authChecked, setAuthChecked] = useState(false);
    const [proxyError, setProxyError] = useState(null);

    const handleAuthenticationStatus = useCallback(async (loggedInUser) => {
        if (loggedInUser?.username) {
            setAuthMode(loggedInUser.auth_mode || "local");
            setIsAuthenticated(true);
            setCurrentUser(loggedInUser);

            setServerStatus(await server.status());

            // the socket may not be connected yet (it is refused before login):
            // the subscription is remembered and sent as soon as it connects
            socket.emit('server status subscribe');
            socket.removeAllListeners('server_status');
            socket.on('server_status', status => {
                setServerStatus(JSON.parse(status));
            });
        }
    },[]);

    // On load ask the backend who we are. In proxy/none mode this succeeds
    // right away, so the login page is never shown.
    useEffect(() => {
        (async () => {
            try {
                const status = await user.status();
                await handleAuthenticationStatus(status);
            } catch (e) {
                // not logged in (local mode): the login page takes over.
                // In proxy mode the 401 says so, show an explanation instead.
                const data = e?.response?.data;
                if (data?.auth_mode === "proxy") {
                    setProxyError(data);
                }
            }
            setAuthChecked(true);
        })();
    }, []);

    const handleLogout = useCallback(async () => {
        const loggedOut = await user.logout();
        if (loggedOut) {
            setIsAuthenticated(false);
            setCurrentUser(null);
        }
    }, []);

    const ProtectedRoute = ({isAuthenticated}) => {
        if (!isAuthenticated) {
            return <Navigate to="/login" state={{from: window.location.pathname}} />;
        }
        return <Outlet/>;
    }

    if (!authChecked) {
        return null;
    }

    if (proxyError) {
        return (
            <div className="h-screen overflow-hidden flex items-center justify-center bg-black">
                <Panel
                    title={t("proxy.title")}
                    content={
                        <p className="text-white max-w-md" id="proxy-error">
                            {proxyError.reason === "untrusted_peer"
                                ? <Trans i18nKey="proxy.untrusted_peer" values={{header: proxyError.header}} components={{code: <code/>}}/>
                                : <Trans i18nKey="proxy.missing_header" values={{header: proxyError.header}} components={{code: <code/>}}/>}
                        </p>
                    }
                />
            </div>
        );
    }

    return (
        <BrowserRouter>
            <ProgressIndicator/>
            <Routes>
                <Route path="login" element={<Login handleLogin={handleAuthenticationStatus}/>}/>

                {/* route with only `element` will cause the proper children to be place in `<Outlet/>` */}
                <Route element={<ProtectedRoute isAuthenticated={isAuthenticated}/> }>
                    <Route element={<Layout handleLogout={handleLogout} serverStatus={serverStatus} isAdmin={currentUser?.role === 'admin'} authMode={authMode} />}>
                        <Route index element={<Controls serverStatus={serverStatus}/>}/>
                        <Route path="saves" element={<Saves serverStatus={serverStatus}/>}/>
                        <Route path="mods" element={<Mods serverStatus={serverStatus}/>}/>
                        <Route path="server-settings" element={<ServerSettings serverStatus={serverStatus}/>}/>
                        <Route path="game-settings" element={<GameSettings serverStatus={serverStatus}/>}/>
                        <Route path="console" element={<Console serverStatus={serverStatus}/>}/>
                        <Route path="logs" element={<Logs serverStatus={serverStatus}/>}/>
                        {authMode === "local" &&
                            <Route path="user-management" element={<UserManagement serverStatus={serverStatus} currentUser={currentUser}/>}/>}
                        <Route path="help" element={<Help serverStatus={serverStatus}/>}/>
                    </Route>
                </Route>
            </Routes>
        </BrowserRouter>
    );
}

export default App;
