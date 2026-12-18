import React, {useState} from "react";
import {useForm} from "react-hook-form";
import Input from "../../../../../components/Input";
import Label from "../../../../../components/Label";
import Button from "../../../../../components/Button";
import modsResource from "../../../../../../api/resources/mods";
import {errorMessage} from "../../../../../../api/client";

const EMAIL_AUTH_REQUIRED = "email-authentication-required";

const FactorioLogin = ({setIsFactorioAuthenticated}) => {

    const {register, handleSubmit} = useForm();
    const [isLoading, setIsLoading] = useState(false);
    // set when factorio asks for the code it mailed to the user
    const [emailAuthMessage, setEmailAuthMessage] = useState(null);
    const [loginError, setLoginError] = useState(null);

    const login = ({username, password, emailCode}) => {
        setIsLoading(true);
        setLoginError(null);
        modsResource.portal.login(username, password, emailCode)
            .then(() => {
                setEmailAuthMessage(null);
                setIsFactorioAuthenticated(true)
            })
            .catch(err => {
                const data = err?.response?.data;
                if (data?.error === EMAIL_AUTH_REQUIRED) {
                    setEmailAuthMessage(data.message || "Factorio sent a verification code to your e-mail address.");
                    if (emailCode) {
                        setLoginError("The verification code was not accepted.");
                    }
                } else {
                    setLoginError(errorMessage(err, "Login failed"));
                }
            })
            .finally(() => setIsLoading(false));
    }

    return (
        <form onSubmit={handleSubmit(login)}>
            <div className="flex mb-4">
                <div className="w-1/2 mr-2">
                    <Label text="Username" htmlFor="username"/>
                    <Input register={register('username', {required: true})}/>
                </div>
                <div className="w-1/2 ml-2">
                    <Label text="Password" htmlFor="password"/>
                    <Input type="password" register={register('password', {required: true})}/>
                </div>
            </div>
            {emailAuthMessage !== null &&
                <div className="mb-4" data-testid="email-auth">
                    <p className="text-orange font-bold mb-2">
                        E-mail verification required: {emailAuthMessage}
                    </p>
                    <Label text="Verification code from e-mail" htmlFor="emailCode"/>
                    <Input register={register('emailCode', {required: true})} hasAutoComplete={false}/>
                </div>
            }
            {loginError !== null &&
                <p className="text-red font-bold mb-4" data-testid="login-error">{loginError}</p>
            }
            <Button isSubmit={true} isLoading={isLoading}>Login</Button>
        </form>
    )
}

export default FactorioLogin;
