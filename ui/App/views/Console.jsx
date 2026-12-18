import Panel from "../components/Panel";
import React, {useEffect, useRef, useState} from "react";
import socket from "../../api/socket";

const Console = ({serverStatus}) => {

    const [logs, setLogs] = useState([]);
    const consoleInput = useRef(null);
    const logEnd = useRef(null);

    useEffect(() => {

        const appendLog = line => {
            setLogs(lines => [...lines, line]);
        }

        socket.on('gamelog', appendLog)
        socket.emit('log subscribe')
        consoleInput.current?.focus();

        return () => {
            socket.off('gamelog', appendLog);
            socket.emit("log unsubscribe")
        }
    }, []);

    useEffect(() => {
        logEnd.current?.scrollIntoView?.({block: "nearest"});
    }, [logs]);

    return (
        <Panel
            title="Console"
            content={
                serverStatus.running
                    ? <>
                        <ul>
                            {logs?.map((log, i) => (
                                // lines starting with "> " are the commands sent from the console, the rest is output
                                <li key={i} className={log.startsWith("> ") ? "text-orange" : undefined}>{log}</li>
                            ))}
                            <li ref={logEnd}/>
                        </ul>
                        <input type="text"
                               className="shadow appearance-none border w-full py-2 px-3 text-black"
                               ref={consoleInput}
                               onKeyDown={e => {
                                   if (e.key === "Enter" && socket) {
                                       socket.emit("command send", consoleInput.current.value);
                                       consoleInput.current.value = ""
                                   }
                               }}
                        />
                    </>
                    : <p className="text-red-light pt-4">
                        The console is not available, because Factorio is not running.
                    </p>
            }
        />
    )
}

export default Console;
