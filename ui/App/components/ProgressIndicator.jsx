import React, {useEffect, useState} from "react";
import {FontAwesomeIcon} from "@fortawesome/react-fontawesome";
import {faSpinner} from "@fortawesome/free-solid-svg-icons";
import {getOperations, subscribeProgress} from "../../progress";

// Fixed banner that lists the running long operations; rendered once in App so it
// stays visible while navigating between pages.
const ProgressIndicator = () => {
    const [operations, setOperations] = useState(getOperations());

    useEffect(() => {
        setOperations(getOperations());
        return subscribeProgress(setOperations);
    }, []);

    if (operations.length === 0) {
        return null;
    }

    return (
        <div data-testid="progress-indicator" role="status"
             className="fixed top-0 left-0 w-full z-50 bg-orange text-black accentuated px-4 py-2">
            {operations.map(op =>
                <div key={op.id} className="font-bold">
                    <FontAwesomeIcon spin icon={faSpinner} className="mr-2"/>
                    {op.label}
                </div>
            )}
            <div className="h-1 mt-1 bg-black bg-opacity-25 overflow-hidden">
                <div className="h-1 bg-black w-1/3 progress-slide"/>
            </div>
        </div>
    );
}

export default ProgressIndicator;
