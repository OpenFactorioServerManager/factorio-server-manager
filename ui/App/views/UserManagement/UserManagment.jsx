import Panel from "../../components/Panel";
import React, {useCallback, useEffect, useState} from "react";
import user from "../../../api/resources/user";
import CreateUserForm from "./components/CreateUserForm";
import ChangePasswordForm from "./components/ChangePasswordForm"
import {faTrashAlt} from "@fortawesome/free-solid-svg-icons";
import {FontAwesomeIcon} from "@fortawesome/react-fontawesome";

const UserManagement = ({currentUser}) => {
    const isAdmin = currentUser?.role === 'admin';

    const [users, setUsers] = useState([]);

    const updateList = useCallback(async () => {
        if (!isAdmin) {
            return;
        }
        const res = await user.list();
        if (res) {
            setUsers(res);
        }
    }, [isAdmin]);

    const deleteUser = useCallback(async (username) => {
        user.delete(username)
            .then(updateList)
            .catch(() => undefined);
    }, [updateList]);

    useEffect(() => {
        updateList()
    }, [updateList]);

    return (
        <>
            {isAdmin && <Panel
                title="List of Users"
                content={
                    <table className="w-full">
                        <thead>
                        <tr className="text-left py-1">
                            <th>Name</th>
                            <th>Role</th>
                            <th>Email</th>
                            <th>Actions</th>
                        </tr>
                        </thead>
                        <tbody>
                        {users.map(user =>
                            <tr className="py-1" key={user.username}>
                                <td className="pr-4">{user.username}</td>
                                <td className="pr-4">{user.role}</td>
                                <td className="pr-4">{user.email}</td>
                                <td>
                                    <FontAwesomeIcon className={`mr-2 ${user.username === currentUser?.username ? "text-gray-light opacity-50 cursor-not-allowed" : "text-red cursor-pointer hover:text-red-light"}`} onClick={() => user.username !== currentUser?.username && deleteUser(user.username)} icon={faTrashAlt}/>
                                </td>
                            </tr>
                        )}
                        </tbody>
                    </table>
                }
                className="mb-4"
            />}
            <Panel
                title="Change Password"
                content={<ChangePasswordForm/>}
                className="mb-4"
            />
            {isAdmin && <Panel
                title="Create User"
                content={<CreateUserForm updateUserList={updateList}/>}
                className="mb-4"
            />}
        </>
    )
}

export default UserManagement;