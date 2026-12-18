import React from "react";

const Textarea = ({register, defaultValue = undefined, rows = 4}) => {
    return (
        <textarea
            className="shadow appearance-none border w-full py-2 px-3 text-black"
            rows={rows}
            defaultValue={defaultValue}
            {...register}
        />
    )
}

export default Textarea;
